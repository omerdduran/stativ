//go:build windows

package output

import "os"

// On Windows we cannot cheaply probe another process without additional
// platform code. Treat an existing lock as live; users can remove a stale
// lock after confirming no build is running.
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_ = p
	return true
}
