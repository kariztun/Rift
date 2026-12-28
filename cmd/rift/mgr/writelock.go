package mgr

import "github.com/kariztun/rift/internal/sysutil"

// lockDir is $RUN without needing InitPaths (the engine's Kharej ops take the write lock too).
func lockDir() string {
	return sysutil.LockDir(P.Run)
}

// WriteLock is the one-writer lock shared by the engine, daemon, console, and web panel.
func WriteLock() (func(), error) {
	return sysutil.WriteLock(P.Run)
}

// withWriteLock runs fn under WriteLock.
func withWriteLock(fn func() error) error {
	unlock, err := WriteLock()
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// AutoLock serializes auto-tunnel trim, reopen, heal migration, and companion sync.
func AutoLock() (func(), error) {
	return sysutil.AutoLock(P.Run)
}

// withAutoLock runs fn under AutoLock.
func withAutoLock(fn func() error) error {
	unlock, err := AutoLock()
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}
