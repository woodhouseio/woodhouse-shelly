package shelly_v1

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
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

// commandStallingDimmer answers polls of the light state and never answers
// commands, which are the requests with a query. The channel receives once for
// each command that arrives. Settings are not served, so the device is never
// added to a bridge.
func commandStallingDimmer(t *testing.T) (string, <-chan struct{}) {
	t.Helper()
	commands := make(chan struct{}, 8)
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.RawQuery != "":
			commands <- struct{}{}
			select {
			case <-r.Context().Done():
			case <-stop:
			}
		case r.URL.Path == "/light/0":
			w.Write([]byte(dimmer2Light))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() {
		close(stop)
		srv.Close()
	})
	return srv.Listener.Addr().String(), commands
}

// startCommand creates a running dimmer and leaves command waiting for the
// device to answer. The returned channel receives its result.
func startCommand(t *testing.T, command func(*ShellyDimmer2) error) (*ShellyDimmer2, <-chan error) {
	t.Helper()
	addr, commands := commandStallingDimmer(t)
	dev, err := NewShellyDimmer2("shellydimmer2-test", "aa:bb:cc:dd:ee:ff", addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() { errc <- command(dev) }()
	select {
	case <-commands:
	case <-time.After(2 * time.Second):
		t.Fatal("command not sent")
	}
	return dev, errc
}

func TestDimmer2CloseDoesNotWaitForUserCommand(t *testing.T) {
	commands := map[string]func(*ShellyDimmer2) error{
		"set light": func(dev *ShellyDimmer2) error {
			on := true
			return dev.setLight(&on, nil, nil)
		},
		"rename": func(dev *ShellyDimmer2) error {
			return dev.handleRename("banana")
		},
		"update": func(dev *ShellyDimmer2) error {
			dev.update.Available.Set(true)
			return dev.handleUpdateStart()
		},
	}
	for name, command := range commands {
		t.Run(name, func(t *testing.T) {
			dev, errc := startCommand(t, command)
			// Long enough for the run loop to poll, and so to wait behind the
			// command.
			time.Sleep(1500 * time.Millisecond)

			start := time.Now()
			dev.Close()
			if d := time.Since(start); d > 2*time.Second {
				t.Errorf("Close took %s", d)
			}
			select {
			case err := <-errc:
				if err == nil {
					t.Error("expected the command to fail")
				}
			case <-time.After(2 * time.Second):
				t.Error("command still blocked after Close")
			}
		})
	}
}

// SetNextIP is called from the discovery loop, which also handles shutdown, so
// it must not wait for a request to the device.
func TestDimmer2SetNextIPDoesNotWaitForUserCommand(t *testing.T) {
	dev, errc := startCommand(t, func(dev *ShellyDimmer2) error {
		on := true
		return dev.setLight(&on, nil, nil)
	})

	start := time.Now()
	dev.SetNextIP("192.0.2.2")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("SetNextIP took %s", d)
	}
	dev.Close()
	<-errc
}
