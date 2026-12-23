//go:build !linux

package main

import "net"

// hasUnsentData is only implemented for Linux, which the container image uses.
func hasUnsentData(*net.TCPConn) bool { return false }
