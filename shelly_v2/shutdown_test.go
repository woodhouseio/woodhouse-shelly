package shelly_v2

import (
	"net"
	"sync"
	"testing"
	"time"

	clientsapi "github.com/jimjibone/woodhouse-api/go/v2/clients"
)

// silentListener accepts connections and never writes to them, so a websocket
// handshake against it hangs.
func silentListener(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var conns []net.Conn
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns = append(conns, c)
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		<-done
		for _, c := range conns {
			c.Close()
		}
	})
	return ln.Addr().String()
}

func TestCommsCloseDoesNotWaitForSilentDevice(t *testing.T) {
	addr := silentListener(t)
	comms, err := NewShellyComms("shellytest-aabbccddeeff", "aabbccddeeff", addr, clientsapi.Device_DEVICE, nil)
	if err != nil {
		t.Fatal(err)
	}
	comms.Start()
	time.Sleep(300 * time.Millisecond)

	start := time.Now()
	comms.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Close took %s", d)
	}
}

func TestCommsCloseAbortsPendingRPC(t *testing.T) {
	addr := silentListener(t)
	comms, err := NewShellyComms("shellytest-aabbccddeeff", "aabbccddeeff", addr, clientsapi.Device_DEVICE, nil)
	if err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() { errc <- comms.RequestSwitchSet(SwitchSet{ID: 0, On: true}) }()
	time.Sleep(300 * time.Millisecond)

	comms.Close()
	select {
	case err := <-errc:
		if err == nil {
			t.Error("expected an error")
		}
	case <-time.After(2 * time.Second):
		t.Error("RPC still pending after Close")
	}
}

// refusedAddr returns a local address that nothing listens on.
func refusedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	return ln.Addr().String()
}

// Discovery and user commands use the device address while the run loop
// changes it. Run with -race.
func TestCommsIPChangeIsSynchronised(t *testing.T) {
	first, second := refusedAddr(t), refusedAddr(t)
	comms, err := NewShellyComms("shellytest-aabbccddeeff", "aabbccddeeff", first, clientsapi.Device_DEVICE, nil)
	if err != nil {
		t.Fatal(err)
	}
	comms.Start()
	defer comms.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	// Long enough for a failed connection, a backoff and another attempt.
	deadline := time.Now().Add(1500 * time.Millisecond)
	go func() {
		defer wg.Done()
		for time.Now().Before(deadline) {
			comms.SetNextIP(second)
			time.Sleep(time.Millisecond)
		}
	}()
	go func() {
		defer wg.Done()
		for time.Now().Before(deadline) {
			_ = comms.RequestSwitchSet(SwitchSet{ID: 0, On: true})
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()
}
