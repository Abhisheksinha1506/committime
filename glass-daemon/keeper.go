package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/hashicorp/errwrap"
)

type Keeper struct {
	mu         sync.RWMutex
	ledgerPath string
	stop       chan struct{}
	stopOnce   sync.Once
	save       chan struct{}

	keeperData *keeperData
}

type keeperData struct {
	Timers map[string]*Timer `json:"timers"`
}

func NewKeeper(path string) (*Keeper, error) {
	k := &Keeper{
		stop: make(chan struct{}),
		save: make(chan struct{}, 1),
		keeperData: &keeperData{
			Timers: map[string]*Timer{},
		},
	}

	k.ledgerPath = filepath.Join(path, "ledger.json")
	return k, k.Load()
}

// Snapshot returns a shallow copy of keeperData with a cloned Timers map
// so callers (e.g. JSON encoding, disk persistence) do not race with mutations.
func (k *Keeper) Snapshot() *keeperData {
	k.mu.RLock()
	defer k.mu.RUnlock()

	timersCopy := make(map[string]*Timer, len(k.keeperData.Timers))
	for dir, t := range k.keeperData.Timers {
		timersCopy[dir] = t
	}

	return &keeperData{
		Timers: timersCopy,
	}
}

func (k *Keeper) UnmarshalJSON(b []byte) error {
	var data keeperData
	if err := json.Unmarshal(b, &data); err != nil {
		return err
	}
	if data.Timers == nil {
		data.Timers = map[string]*Timer{}
	}

	k.mu.Lock()
	k.keeperData = &data
	k.mu.Unlock()
	return nil
}

func (k *Keeper) MarshalJSON() ([]byte, error) {
	return json.Marshal(k.Snapshot())
}

func (k *Keeper) Add(t *Timer) error {
	dir := t.Dir()

	k.mu.Lock()
	if tt, ok := k.keeperData.Timers[dir]; !ok {
		log.Printf("New timer '%s' for keeper, adding to collection...", dir)
		k.keeperData.Timers[dir] = t
		t.SetSave(k.save)
	} else {
		log.Printf("Timer '%s' exists for keeper, unpausing...", dir)
		t = tt
	}
	k.mu.Unlock()

	if t.IsPaused() && t.IsRunning() {
		t.Unpause()
	}
	t.Start()
	return nil
}

func (k *Keeper) Get(dir string) (*Timer, error) {
	k.mu.RLock()
	t, ok := k.keeperData.Timers[dir]
	k.mu.RUnlock()

	if ok {
		return t, nil
	}

	return nil, fmt.Errorf("No known timer for '%s'", dir)
}

func (k *Keeper) Remove(dir string) error {
	k.mu.Lock()
	t, ok := k.keeperData.Timers[dir]
	if ok {
		delete(k.keeperData.Timers, dir)
	}
	k.mu.Unlock()

	if !ok {
		return fmt.Errorf("No known timer for '%s'", dir)
	}

	k.emitSave()
	t.Stop()
	return nil
}

func (k *Keeper) emitSave() {
	select {
	case k.save <- struct{}{}:
	default:
	}
}

func (k *Keeper) Stop() {
	k.stopOnce.Do(func() {
		close(k.stop)
	})
}

func (k *Keeper) Start() {
	log.Printf("Started time keeper on %s", time.Now())
	defer func() {
		log.Printf("Stopped time keeper on %s", time.Now())
	}()

	for {
		if err := k.Save(); err != nil {
			log.Printf("Error while saving to ledger: %s", err)
		}

		select {
		case <-k.stop:
			return
		case <-k.save:
		}
	}
}

func (k *Keeper) Load() error {
	f, err := os.Open(k.ledgerPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return errwrap.Wrapf(fmt.Sprintf("Failed to open '%s': {{err}}", k.ledgerPath), err)
		}
		return nil
	}
	defer f.Close()

	var data keeperData
	dec := json.NewDecoder(f)
	if err := dec.Decode(&data); err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to decode JSON in '%s': {{err}}", k.ledgerPath), err)
	}
	if data.Timers == nil {
		data.Timers = map[string]*Timer{}
	}

	toStart := make([]*Timer, 0, len(data.Timers))
	k.mu.Lock()
	k.keeperData = &data
	for _, t := range k.keeperData.Timers {
		t.SetSave(k.save)
		if !t.IsPaused() {
			toStart = append(toStart, t)
		}
	}
	k.mu.Unlock()

	for _, t := range toStart {
		t.Start()
	}

	return nil
}

func (k *Keeper) Save() error {
	snap := k.Snapshot()
	payload, err := json.Marshal(snap)
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Error marshaling ledger for '%s': {{err}}", k.ledgerPath), err)
	}

	f, err := os.OpenFile(k.ledgerPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0666)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := f.Write(payload); err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Error saving ledger to '%s': {{err}}", k.ledgerPath), err)
	}

	return nil
}
