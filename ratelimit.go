package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
)

func reserveRequest(s service) error {
	dir := filepath.Join(host.StorageGetStoragePath(), s.name)
	return reserveSlot(dir, s, time.Now)
}

// Each plugin call gets its own WASM instance. Atomic mkdir on the shared mount
// admits one call per slot, and skipping adjacent slots enforces spacing at slot boundaries. A cancelled call can only occupy its own slot.
func reserveSlot(dir string, s service, now func() time.Time) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return retryLater(s.name, time.Minute)
	}
	current := now()
	slot := current.UnixNano() / int64(s.interval)
	path := filepath.Join(dir, strconv.FormatInt(slot, 10))
	if err := os.Mkdir(path, 0700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return retryLater(s.name, s.interval)
		}
		return retryLater(s.name, time.Minute)
	}
	previous := filepath.Join(dir, strconv.FormatInt(slot-1, 10))
	if _, err := os.Stat(previous); err == nil {
		_ = os.Remove(path)
		return retryLater(s.name, s.interval)
	} else if !errors.Is(err, os.ErrNotExist) {
		return retryLater(s.name, time.Minute)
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
		return retryLater(s.name, s.interval)
	}
	return nil
}
