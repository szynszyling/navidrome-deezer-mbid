package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
)

var errSlotBusy = errors.New("request slot occupied")

func reserveRequest(s service) error {
	dir := filepath.Join(host.StorageGetStoragePath(), s.name)
	return waitForSlot(dir, s, time.Now, time.Sleep)
}

func claimIdentity(key string) (func(), error) {
	dir := filepath.Join(host.StorageGetStoragePath(), "identity-load", fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
	// Each Wasm call has a 30-second timeout. The next slot also observes this
	// lease, so a terminated caller cannot strand a lock indefinitely.
	lease := service{"Artist identity", time.Minute}
	now := time.Now()
	slot := now.UnixNano() / int64(lease.interval)
	marker := filepath.Join(dir, strconv.FormatInt(slot, 10))
	release := func() {
		_ = os.Remove(marker)
		_ = os.Remove(dir)
	}
	if err := reserveSlot(dir, lease, func() time.Time { return now }); err != nil {
		if errors.Is(err, errSlotBusy) {
			return nil, &lookupError{provider: lease.name, reason: "lookup_in_flight", delay: time.Second}
		}
		return nil, err
	}
	if time.Now().UnixNano()/int64(lease.interval) != slot {
		release()
		return nil, &lookupError{provider: lease.name, reason: "lookup_in_flight", delay: time.Second}
	}
	return release, nil
}

// The provider slots use wall time. Some Navidrome versions also expose a
// synthetic monotonic clock and an immediate WASI sleep, so measure the wait
// against wall time and yield to the host when a sleep has no effect.
func waitForSlot(dir string, s service, now func() time.Time, sleep func(time.Duration)) error {
	deadline := now().Round(0).Add(6 * time.Second)
	pollEvery := min(s.interval/4, 250*time.Millisecond)
	busy := &lookupError{provider: s.name, reason: "local_rate_limit", delay: 2 * s.interval}
	for {
		err := reserveSlot(dir, s, now)
		if !errors.Is(err, errSlotBusy) {
			return err
		}
		before := now().Round(0)
		remaining := deadline.Sub(before)
		if remaining <= 0 {
			return busy
		}
		delay := min(pollEvery, remaining)
		sleep(delay)
		if now().Round(0).Sub(before) < delay/2 {
			return busy
		}
	}
}

// Each plugin call gets its own WASM instance. Atomic mkdir on the shared mount
// admits one call per slot, and skipping adjacent slots enforces spacing at slot boundaries. A cancelled call can only occupy its own slot.
func reserveSlot(dir string, s service, now func() time.Time) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return &lookupError{provider: s.name, reason: "local_storage", delay: time.Minute}
	}
	current := now()
	slot := current.UnixNano() / int64(s.interval)
	path := filepath.Join(dir, strconv.FormatInt(slot, 10))
	if err := os.Mkdir(path, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errSlotBusy
		}
		return &lookupError{provider: s.name, reason: "local_storage", delay: time.Minute}
	}
	previous := filepath.Join(dir, strconv.FormatInt(slot-1, 10))
	if _, err := os.Stat(previous); err == nil {
		_ = os.Remove(path)
		return errSlotBusy
	} else if !errors.Is(err, os.ErrNotExist) {
		return &lookupError{provider: s.name, reason: "local_storage", delay: time.Minute}
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			id, parseErr := strconv.ParseInt(entry.Name(), 10, 64)
			if parseErr == nil && id < slot-1 {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
	if now().UnixNano()/int64(s.interval) != slot {
		return errSlotBusy
	}
	return nil
}
