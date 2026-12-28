//go:build linux

package sysutil

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

var errWriteBusy = errors.New("another change is being saved, try again")

// LockDir returns the runtime directory used for lock files.
func LockDir(runOverride string) string {
	if runOverride != "" {
		return runOverride
	}
	if v := os.Getenv("RIFT_RUN"); v != "" {
		return v
	}
	prefix := os.Getenv("RIFT_PREFIX")
	if prefix == "" {
		prefix = "rift"
	}
	return "/run/" + prefix
}

func namedLock(runOverride, name string, wait time.Duration) (func(), error) {
	dir := LockDir(runOverride)
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, nil // no run dir (a test or read-only box): nothing else can write here either
	}
	for end := time.Now().Add(wait); unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil; {
		if time.Now().After(end) {
			f.Close()
			return nil, errWriteBusy
		}
		time.Sleep(50 * time.Millisecond)
	}
	return func() { unix.Flock(int(f.Fd()), unix.LOCK_UN); f.Close() }, nil
}

// WriteLock takes a blocking flock on <runDir>/write.lock (waiting up to 10s).
// Shared by the engine, daemon, console, and web panel so config writes never interleave.
func WriteLock(runOverride string) (func(), error) {
	return namedLock(runOverride, "write.lock", 10*time.Second)
}

// AutoLock serializes auto-tunnel trim, reopen, heal migration, and companion sync without
// blocking inner WriteLock calls made by SetValue/writeFile0600.
func AutoLock(runOverride string) (func(), error) {
	return namedLock(runOverride, "auto.lock", 30*time.Second)
}
