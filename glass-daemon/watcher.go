package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// DirEvent represents a debounced filesystem activity event in a directory.
type DirEvent struct {
	dir string
}

// Dir returns the directory path where activity occurred.
func (e DirEvent) Dir() string {
	return e.dir
}

// Watcher abstracts directory monitoring so implementations can be swapped or mocked.
type Watcher interface {
	Start() (<-chan DirEvent, error)
	Events() <-chan DirEvent
	Errors() <-chan error
	Stop() error
}

type fsnotifyWatcher struct {
	root      string
	recursive bool
	latency   time.Duration

	fsw    *fsnotify.Watcher
	events chan DirEvent
	errors chan error
	done   chan struct{}
	once   sync.Once
	wg     sync.WaitGroup
}

// NewWatcher creates a filesystem Watcher backed by fsnotify.
func NewWatcher(dir string, recursive bool, latency time.Duration) (Watcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	w := &fsnotifyWatcher{
		root:      dir,
		recursive: recursive,
		latency:   latency,
		fsw:       fsw,
		events:    make(chan DirEvent, 16),
		errors:    make(chan error, 16),
		done:      make(chan struct{}),
	}

	if err := w.addDir(dir); err != nil {
		_ = fsw.Close()
		return nil, err
	}

	return w, nil
}

func (w *fsnotifyWatcher) addDir(dir string) error {
	if !w.recursive {
		return w.fsw.Add(dir)
	}

	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			if err := w.fsw.Add(path); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *fsnotifyWatcher) Start() (<-chan DirEvent, error) {
	w.wg.Add(1)
	go w.loop()
	return w.events, nil
}

func (w *fsnotifyWatcher) Events() <-chan DirEvent {
	return w.events
}

func (w *fsnotifyWatcher) Errors() <-chan error {
	return w.errors
}

func (w *fsnotifyWatcher) Stop() error {
	var err error
	w.once.Do(func() {
		close(w.done)
		err = w.fsw.Close()
	})
	w.wg.Wait()
	return err
}

func (w *fsnotifyWatcher) loop() {
	defer w.wg.Done()
	var (
		timer   *time.Timer
		timerCh <-chan time.Time
		pending DirEvent
	)

	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerCh = nil
		}
	}

	for {
		select {
		case <-w.done:
			stopTimer()
			return
		case ev, ok := <-w.fsw.Events:
			if !ok {
				stopTimer()
				return
			}
			if w.recursive && ev.Has(fsnotify.Create) {
				if info, err := os.Stat(ev.Name); err == nil && info.IsDir() && filepath.Base(ev.Name) != ".git" {
					_ = w.addDir(ev.Name)
				}
			}
			pending = DirEvent{dir: filepath.Dir(ev.Name)}
			if w.latency <= 0 {
				select {
				case w.events <- pending:
				case <-w.done:
					return
				}
			} else if timer == nil {
				timer = time.NewTimer(w.latency)
				timerCh = timer.C
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(w.latency)
			}
		case <-timerCh:
			timer = nil
			timerCh = nil
			select {
			case w.events <- pending:
			case <-w.done:
				return
			}
		case err, ok := <-w.fsw.Errors:
			if !ok {
				stopTimer()
				return
			}
			select {
			case w.errors <- err:
			case <-w.done:
				return
			}
		}
	}
}
