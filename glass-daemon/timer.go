package main

import (
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/hashicorp/errwrap"

	"github.com/Abhisheksinha1506/committime/config"
)

type timerData struct {
	Failed    string        `json:"failed"`
	Paused    bool          `json:"paused"`
	Dir       string        `json:"conf_path"`
	Latency   time.Duration `json:"latency"`
	Timeout   time.Duration `json:"timeout"`
	MBU       time.Duration `json:"mbu"`
	Time      time.Duration `json:"time"`
	HumanTime time.Duration `json:"human_time"`
	AITime    time.Duration `json:"ai_time"`
	Source    string        `json:"source,omitempty"`
}

// NormalizeSource normalizes an attribution source to "ai" or "human".
func NormalizeSource(source string) string {
	if source == "ai" {
		return "ai"
	}
	return "human"
}

type Timer struct {
	mu        sync.Mutex
	wg        sync.WaitGroup
	running   bool
	timerData *timerData
	monitor   Watcher
	save      chan struct{}
	stopCh    chan struct{}
	reset     chan struct{}
}

func NewTimer(dir string) (*Timer, error) {
	t := &Timer{
		timerData: &timerData{
			Dir:     dir,
			MBU:     time.Minute,
			Latency: time.Millisecond * 50,
			Timeout: time.Minute * 4,
		},
	}

	return t, nil
}

// Start is called when the service loads state from the ledger or when a new timer is added.
func (t *Timer) Start() {
	t.mu.Lock()
	if t.running && t.timerData.Failed == "" {
		t.mu.Unlock()
		return
	}
	dir := t.timerData.Dir
	latency := t.timerData.Latency
	existingMon := t.monitor
	wasRunning := t.running
	t.mu.Unlock()

	var failedMsg string
	sysdir, err := SystemTimeglassPathCreateIfNotExist()
	if err != nil {
		err = errwrap.Wrapf("Failed to read system config: {{err}}", err)
		failedMsg = err.Error()
	}

	conf, err := config.ReadConfig(dir, sysdir)
	if err != nil {
		err = errwrap.Wrapf(fmt.Sprintf("Failed to read configuration for '%s': {{err}}, using default", dir), err)
		failedMsg = err.Error()
		conf = config.DefaultConfig
	}

	var wakeup <-chan DirEvent
	var merrs <-chan error
	mon := existingMon
	if mon == nil {
		mon, err = NewWatcher(dir, true, latency)
		if err != nil {
			err = errwrap.Wrapf(fmt.Sprintf("Failed to create monitor for directory '%s': {{err}}", dir), err)
			failedMsg = err.Error()
			log.Print(err)
			mon = nil
		} else {
			wakeup, err = mon.Start()
			if err != nil {
				err = errwrap.Wrapf("Failed to start monitor: {{err}}", err)
				failedMsg = err.Error()
				log.Print(err)
			}
			merrs = mon.Errors()
		}
	} else {
		wakeup = mon.Events()
		merrs = mon.Errors()
	}

	t.mu.Lock()
	// If Stop() was called while we were initializing, don't start.
	if wasRunning && !t.running {
		t.mu.Unlock()
		if existingMon == nil && mon != nil {
			_ = mon.Stop()
		}
		return
	}
	if t.running && t.timerData.Failed == "" {
		t.mu.Unlock()
		if existingMon == nil && mon != nil {
			_ = mon.Stop()
		}
		return
	}

	t.timerData.Failed = failedMsg
	t.timerData.MBU = time.Duration(conf.MBU)
	t.timerData.Timeout = 4 * t.timerData.MBU
	t.monitor = mon
	t.timerData.Paused = false

	mbu := t.timerData.MBU
	timeout := t.timerData.Timeout

	alreadyRunning := t.running
	var stopCh chan struct{}
	var resetCh chan struct{}
	if !alreadyRunning {
		t.stopCh = make(chan struct{})
		t.reset = make(chan struct{}, 1)
		t.running = true
		stopCh = t.stopCh
		resetCh = t.reset
	}
	t.mu.Unlock()

	log.Printf("Timer for project '%s' was started (and unpaused) explicitely", dir)

	if alreadyRunning {
		t.EmitSave()
		return
	}

	t.wg.Add(2)

	// Handle stops, pauses, timeouts, and wakeups.
	go func() {
		defer t.wg.Done()
		for {
			t.EmitSave()
			select {
			case <-stopCh:
				log.Printf("Timer for project '%s' was stopped (and paused) explicitely", dir)
				return
			case merr := <-merrs:
				if merr != nil {
					log.Printf("Monitor Error: %s", merr)
					t.mu.Lock()
					t.timerData.Failed = merr.Error()
					t.mu.Unlock()
				}
			case <-time.After(timeout):
				t.mu.Lock()
				wasPaused := t.timerData.Paused
				if !wasPaused {
					t.timerData.Paused = true
				}
				t.mu.Unlock()
				if !wasPaused {
					log.Printf("Timer for project '%s' timed out after %s", dir, timeout)
					log.Printf("Timer for project '%s' was paused", dir)
				}
			case ev := <-wakeup:
				t.mu.Lock()
				wasPaused := t.timerData.Paused
				if wasPaused {
					t.timerData.Paused = false
				}
				t.mu.Unlock()
				if wasPaused {
					log.Printf("Timer for project '%s' woke up after some activity in '%s'", dir, ev.Dir())
					log.Printf("Timer for project '%s' was unpaused", dir)
				} else {
					log.Printf("Timer saw activity for project '%s' in '%s' but is already unpaused", dir, ev.Dir())
				}
			}
		}
	}()

	// Handle time accumulation and resets.
	go func() {
		defer t.wg.Done()
		for {
			t.mu.Lock()
			if !t.timerData.Paused {
				t.timerData.Time += mbu
				if t.timerData.Source == "ai" {
					t.timerData.AITime += mbu
				} else {
					t.timerData.HumanTime += mbu
				}
			}
			t.mu.Unlock()

			t.EmitSave()
			select {
			case <-stopCh:
				return
			case <-resetCh:
				t.mu.Lock()
				t.timerData.Time = 0
				t.timerData.HumanTime = 0
				t.timerData.AITime = 0
				t.mu.Unlock()
				log.Printf("Timer for project '%s' was reset", dir)
			case <-time.After(mbu):
			}
		}
	}()
}

func (t *Timer) Pause() {
	t.mu.Lock()
	if !t.running || t.timerData.Paused {
		t.mu.Unlock()
		return
	}
	t.timerData.Paused = true
	dir := t.timerData.Dir
	t.mu.Unlock()

	log.Printf("Timer for project '%s' was paused", dir)
}

func (t *Timer) Unpause() {
	t.mu.Lock()
	if !t.running || !t.timerData.Paused {
		t.mu.Unlock()
		return
	}
	t.timerData.Paused = false
	dir := t.timerData.Dir
	t.mu.Unlock()

	log.Printf("Timer for project '%s' was unpaused", dir)
}

func (t *Timer) Reset() {
	t.mu.Lock()
	if !t.running {
		t.timerData.Time = 0
		t.timerData.HumanTime = 0
		t.timerData.AITime = 0
		t.mu.Unlock()
		return
	}
	resetCh := t.reset
	stopCh := t.stopCh
	t.mu.Unlock()

	select {
	case resetCh <- struct{}{}:
	case <-stopCh:
	default:
	}
}

func (t *Timer) Stop() {
	t.mu.Lock()
	if !t.running {
		t.mu.Unlock()
		return
	}
	mon := t.monitor
	t.monitor = nil
	stopCh := t.stopCh
	t.timerData.Paused = true
	t.running = false
	t.mu.Unlock()

	if mon != nil {
		if err := mon.Stop(); err != nil {
			log.Print(errwrap.Wrapf("Failed to stop monitor: {{err}}", err))
		}
	}

	close(stopCh)
	t.wg.Wait()
}

func (t *Timer) EmitSave() {
	t.mu.Lock()
	ch := t.save
	t.mu.Unlock()

	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (t *Timer) SetSave(ch chan struct{}) {
	t.mu.Lock()
	t.save = ch
	t.mu.Unlock()
}

func (t *Timer) HasFailed() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.timerData.Failed
}

func (t *Timer) IsPaused() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.timerData.Paused
}

func (t *Timer) IsRunning() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.running
}

func (t *Timer) HasMonitor() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.monitor != nil
}

func (t *Timer) MBU() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.timerData.MBU
}

func (t *Timer) Time() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.timerData.Time
}

func (t *Timer) HumanTime() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.timerData.HumanTime
}

func (t *Timer) AITime() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.timerData.AITime
}

func (t *Timer) Source() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return NormalizeSource(t.timerData.Source)
}

func (t *Timer) SetSource(source string) {
	t.mu.Lock()
	t.timerData.Source = NormalizeSource(source)
	t.mu.Unlock()
	t.EmitSave()
}

func (t *Timer) AddTime(d time.Duration, source string) {
	norm := NormalizeSource(source)
	t.mu.Lock()
	t.timerData.Time += d
	if norm == "ai" {
		t.timerData.AITime += d
	} else {
		t.timerData.HumanTime += d
	}
	t.mu.Unlock()
	t.EmitSave()
}

func (t *Timer) Dir() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.timerData.Dir
}

func (t *Timer) UnmarshalJSON(b []byte) error {
	var data timerData
	if err := json.Unmarshal(b, &data); err != nil {
		return err
	}
	t.mu.Lock()
	t.timerData = &data
	t.mu.Unlock()
	return nil
}

func (t *Timer) MarshalJSON() ([]byte, error) {
	t.mu.Lock()
	snapshot := *t.timerData
	t.mu.Unlock()
	return json.Marshal(&snapshot)
}
