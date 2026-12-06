//go:build !windows

package secrets

import (
	"fmt"
	"os"
	"syscall"
)

func verifyTrustedInfo(path string, info os.FileInfo) error {
	if perm := info.Mode().Perm(); perm&0022 != 0 {
		return fmt.Errorf("path %q has group/world-writable permissions %04o", path, perm)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		if euid := uint32(os.Geteuid()); st.Uid != euid {
			return fmt.Errorf("path %q is owned by uid %d, expected %d", path, st.Uid, euid)
		}
	}
	return nil
}
