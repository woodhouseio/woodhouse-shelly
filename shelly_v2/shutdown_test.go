package shelly_v2

import (
	"net"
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
