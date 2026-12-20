package shelly_v1

import (
	"context"
	"net"
	"testing"
	"time"
)

// silentListener accepts connections and never writes to them.
func silentListener(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var conns []net.Conn
	go func() {
		defer func() {
			for _, c := range conns {
				c.Close()
			}
		}()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns = append(conns, c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String()
}

func TestRestCancelAbortsRequest(t *testing.T) {
	addr := silentListener(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)

	start := time.Now()
	_, err := NewRest(addr).GetSettings(ctx)
	if err == nil {
		t.Fatal("expected an error")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("request took %s after cancel", d)
	}
}

func TestDimmer2CloseDoesNotWaitForSilentDevice(t *testing.T) {
	addr := silentListener(t)
	dev, err := newShellyDimmer2("shellydimmer2-test", "aa:bb:cc:dd:ee:ff", addr, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Start the run loop as NewShellyDimmer2 does, but with the first
	// requests in flight when Close is called.
	ctx, cancel := context.WithCancel(context.Background())
	dev.close = cancel
	errc := make(chan error, 1)
	go func() { errc <- dev.updateInfo(ctx) }()
	dev.wg.Add(1)
	go dev.run(ctx)
	time.Sleep(200 * time.Millisecond)

	start := time.Now()
	dev.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Close took %s", d)
	}
	select {
	case <-errc:
	case <-time.After(2 * time.Second):
		t.Error("updateInfo still blocked after Close")
	}
}
