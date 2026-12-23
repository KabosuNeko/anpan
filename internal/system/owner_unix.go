//go:build !windows

package system

import (
	"os"
	"syscall"
)

// copyOwner gives f the owner of old, which differs when anpan runs with sudo.
func copyOwner(f *os.File, old os.FileInfo) bool {
	st, ok := old.Sys().(*syscall.Stat_t)
	return ok && f.Chown(int(st.Uid), int(st.Gid)) == nil
}
