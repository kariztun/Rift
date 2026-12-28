//go:build !linux && !windows

package rift

func totalSystemRAMMB() int {
	return 0
}
