//go:build !windows

package updater

import "syscall"

// availableDiskBytes reports the free bytes on the filesystem holding dir.
func availableDiskBytes(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
