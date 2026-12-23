package main

import (
	"net"

	"golang.org/x/sys/unix"
)

// hasUnsentData reports whether the kernel still holds data that the client has
// not confirmed.
func hasUnsentData(conn *net.TCPConn) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	unsent := false
	_ = raw.Control(func(fd uintptr) {
		info, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
		unsent = err == nil && info.State != unix.BPF_TCP_CLOSE && (info.Unacked > 0 || info.Notsent_bytes > 0)
	})
	return unsent
}
