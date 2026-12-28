//go:build !linux

package sysutil

import "os"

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

// WriteLock is a no-op off Linux.
func WriteLock(runOverride string) (func(), error) {
	return func() {}, nil
}

// AutoLock is a no-op off Linux.
func AutoLock(runOverride string) (func(), error) {
	return func() {}, nil
}
