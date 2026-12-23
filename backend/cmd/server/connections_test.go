package main

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLimitConnections(t *testing.T) {
	tests := []struct {
		name     string
		max      int
		open     int // idle connections held by other clients
		wantWait bool
	}{
		{name: "below the limit", max: 3, open: 2},
		{name: "at the limit", max: 2, open: 2, wantWait: true},
		{name: "no limit", max: 0, open: 20},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			srv := newHTTPServer("", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			go func() { _ = srv.Serve(limitConnections(ln, tt.max)) }()
			t.Cleanup(func() { _ = srv.Close() })

			var held []net.Conn
			for range tt.open {
				conn, err := net.Dial("tcp", ln.Addr().String())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = conn.Close() })
				held = append(held, conn)
			}

			answered := make(chan error, 1)
			go func() {
				resp, err := http.Get("http://" + ln.Addr().String())
				if err == nil {
					_ = resp.Body.Close()
				}
				answered <- err
			}()
			if tt.wantWait {
				select {
				case err := <-answered:
					t.Fatalf("the request did not wait for a free connection (error: %v)", err)
				case <-time.After(200 * time.Millisecond):
				}
				_ = held[0].Close() // makes room
			}
			select {
			case err := <-answered:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the request was not answered")
			}
		})
	}
}

func TestLimitConnectionsCountsUnsentData(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only implemented for Linux")
	}
	old := drainTimeout
	t.Cleanup(func() { drainTimeout = old })
	body := strings.Repeat("x", 100<<10) // fits in the server's buffer, not in the client's

	tests := []struct {
		name         string
		drainTimeout time.Duration
		read         bool
	}{
		{name: "client reads late", drainTimeout: time.Minute, read: true},
		{name: "client never reads", drainTimeout: 500 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			drainTimeout = tt.drainTimeout
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			srv := newHTTPServer("", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
			go func() { _ = srv.Serve(limitConnections(ln, 1)) }()
			t.Cleanup(func() { _ = srv.Close() })

			slow, err := (&net.Dialer{Control: func(_, _ string, c syscall.RawConn) error {
				return c.Control(func(fd uintptr) { _ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 4096) })
			}}).Dial("tcp", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = slow.Close() })
			if _, err := io.WriteString(slow, "GET / HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n"); err != nil {
				t.Fatal(err)
			}

			answered := make(chan error, 1)
			go func() {
				resp, err := http.Get("http://" + ln.Addr().String())
				if err == nil {
					_ = resp.Body.Close()
				}
				answered <- err
			}()
			select {
			case err := <-answered:
				t.Fatalf("the request did not wait for the unsent data (error: %v)", err)
			case <-time.After(200 * time.Millisecond):
			}
			if tt.read {
				resp, err := http.ReadResponse(bufio.NewReader(slow), nil)
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err != nil || len(got) != len(body) {
					t.Errorf("got %d bytes and error %v, want %d bytes", len(got), err, len(body))
				}
			}
			select {
			case err := <-answered:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the request was not answered")
			}
		})
	}
}

func TestCheckHealth(t *testing.T) {
	ln, err := net.Listen("tcp", healthAddr("0"))
	if err != nil {
		t.Fatal(err)
	}
	srv := newHealthServer()
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	if ip := ln.Addr().(*net.TCPAddr).IP; !ip.IsLoopback() {
		t.Errorf("the health server listens on %s, which others can reach", ip)
	}

	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	unused, err := net.Listen("tcp", healthAddr("0"))
	if err != nil {
		t.Fatal(err)
	}
	_ = unused.Close()

	tests := []struct {
		name, addr string
		wantErr    bool
	}{
		{name: "healthy", addr: ln.Addr().String()},
		{name: "error status", addr: other.Listener.Addr().String(), wantErr: true},
		{name: "not running", addr: unused.Addr().String(), wantErr: true},
		{name: "port not set", addr: ":", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, port, err := net.SplitHostPort(tt.addr)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkHealth(port); (err != nil) != tt.wantErr {
				t.Errorf("error = %v, want error %v", err, tt.wantErr)
			}
		})
	}
}
