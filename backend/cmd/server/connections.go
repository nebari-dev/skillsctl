package main

import (
	"net"
	"sync"
	"time"
)

// defaultMaxConnections keeps the server within the chart's memory limit when
// every connection uses as much memory as it can without a valid token.
const defaultMaxConnections = 512

// socketBuffer limits what the kernel stores for each direction of a
// connection. It would otherwise grow to several megabytes. Linux doubles this
// value for its own overhead.
const socketBuffer = 128 << 10

// drainTimeout is how long a closed connection can take to deliver the rest of
// its response.
var drainTimeout = 30 * time.Second // shortened in tests

// limitConnections makes new connections wait while max are open. Zero means no
// limit.
func limitConnections(ln net.Listener, max int) net.Listener {
	if max == 0 {
		return ln
	}
	return &limitedListener{Listener: ln, slots: make(chan struct{}, max)}
}

// limitedListener is used instead of netutil.LimitListener, which stops counting
// a connection when it is closed. The kernel keeps the data that the client has
// not received yet, so clients that never read could still use up the memory.
type limitedListener struct {
	net.Listener
	slots chan struct{}
}

func (l *limitedListener) Accept() (net.Conn, error) {
	l.slots <- struct{}{}
	conn, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	tcp := conn.(*net.TCPConn)
	_ = tcp.SetReadBuffer(socketBuffer)
	_ = tcp.SetWriteBuffer(socketBuffer)
	return &limitedConn{TCPConn: tcp, release: func() { <-l.slots }}, nil
}

type limitedConn struct {
	*net.TCPConn
	closeOnce sync.Once
	closeErr  error
	release   func()
}

// Close waits until the client has received everything, and drops what is left
// after drainTimeout.
func (c *limitedConn) Close() error {
	c.closeOnce.Do(func() {
		defer c.release()
		deadline := time.Now().Add(drainTimeout)
		for wait := time.Millisecond; hasUnsentData(c.TCPConn); wait = min(2*wait, 100*time.Millisecond) {
			if time.Now().After(deadline) {
				_ = c.SetLinger(0)
				break
			}
			time.Sleep(wait)
		}
		c.closeErr = c.TCPConn.Close()
	})
	return c.closeErr
}
