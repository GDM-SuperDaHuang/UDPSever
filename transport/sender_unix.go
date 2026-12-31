//go:build !windows

package transport

import "syscall"

func sendto(fd int, p []byte, to syscall.Sockaddr) error {
	return syscall.Sendto(fd, p, 0, to)
}

func closeFD(fd int) error {
	return syscall.Close(fd)
}

// socketIsIPv6 判断 fd 对应的 socket 是否为 IPv6（含双栈）。
func socketIsIPv6(fd int) (bool, error) {
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		return false, err
	}
	_, ok := sa.(*syscall.SockaddrInet6)
	return ok, nil
}
