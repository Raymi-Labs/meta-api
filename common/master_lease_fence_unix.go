//go:build linux || darwin

package common

import "golang.org/x/sys/unix"

func init() {
	tryMasterFence = func(path string) (func(), error) {
		// A raw CLOEXEC fd, not an os.File subject to garbage collection.
		fd, err := unix.Open(path, unix.O_RDWR|unix.O_CREAT|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
		if err != nil {
			return nil, err
		}
		if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
			_ = unix.Close(fd)
			if err == unix.EWOULDBLOCK {
				return nil, nil
			}
			return nil, err
		}
		return func() { _ = unix.Close(fd) }, nil
	}
}
