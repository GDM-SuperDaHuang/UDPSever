//go:build windows

package transport

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func htons(p uint16) uint16 {
	return p<<8 | p>>8
}

// sendto 在 Windows 上标准库 syscall.Sendto 是未实现桩函数，这里直接调用 WSASendTo。
func sendto(fd int, p []byte, to syscall.Sockaddr) error {
	var (
		raw    *windows.RawSockaddrAny
		rawLen int32
		inet4  windows.RawSockaddrInet4
		inet6  windows.RawSockaddrInet6
	)
	switch sa := to.(type) {
	case *syscall.SockaddrInet4:
		inet4.Family = windows.AF_INET
		inet4.Port = htons(uint16(sa.Port))
		inet4.Addr = sa.Addr
		raw = (*windows.RawSockaddrAny)(unsafe.Pointer(&inet4))
		rawLen = int32(unsafe.Sizeof(inet4))
	case *syscall.SockaddrInet6:
		inet6.Family = windows.AF_INET6
		inet6.Port = htons(uint16(sa.Port))
		inet6.Addr = sa.Addr
		inet6.Scope_id = sa.ZoneId
		raw = (*windows.RawSockaddrAny)(unsafe.Pointer(&inet6))
		rawLen = int32(unsafe.Sizeof(inet6))
	default:
		return syscall.EINVAL
	}

	var (
		sent uint32
		buf  *byte
	)
	if len(p) > 0 {
		buf = &p[0]
	}
	bufs := windows.WSABuf{Len: uint32(len(p)), Buf: buf}
	if err := windows.WSASendTo(windows.Handle(fd), &bufs, 1, &sent, 0, raw, rawLen, nil, nil); err != nil {
		return err
	}
	if int(sent) != len(p) {
		return syscall.EIO
	}
	return nil
}

func closeFD(fd int) error {
	return syscall.CloseHandle(syscall.Handle(fd))
}

// socketIsIPv6 判断 fd 对应的 socket 是否为 IPv6（含双栈）。
func socketIsIPv6(fd int) (bool, error) {
	sa, err := windows.Getsockname(windows.Handle(fd))
	if err != nil {
		return false, err
	}
	switch sa.(type) {
	case *windows.SockaddrInet6:
		return true, nil
	case *windows.SockaddrInet4:
		return false, nil
	default:
		return false, fmt.Errorf("transport: unexpected sockaddr type %T", sa)
	}
}
