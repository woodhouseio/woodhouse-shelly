package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
	"github.com/jimjibone/log"
	"github.com/jimjibone/wh/v2/bridges"
	"github.com/woodhouseio/woodhouse-shelly/shelly_v1"
	"github.com/woodhouseio/woodhouse-shelly/shelly_v2"
)

func shellyStuff(wg *sync.WaitGroup, ctx context.Context, client *bridges.Bridge) error {
	defer wg.Done()

	log.Infof("shelly started")
	defer log.Infof("shelly finished")

	// Use mDNS to discover Shelly devices. The browse goroutine stops when
	// ctx is cancelled.
	entries := make(chan *zeroconf.ServiceEntry)
	go browseLoop(ctx, func(ctx context.Context) error {
		return browseOnce(ctx, entries)
	}, minBrowseRetry, maxBrowseRetry)

	devices_v1 := make(map[string]shelly_v1.Device)
	devices_v2 := make(map[string]shelly_v2.Device)

	// Get devices to close when we're exiting.
	defer func() {
		// Close concurrently: each Close waits for the device's goroutine,
		// and shutdown has a hard deadline.
		var closing sync.WaitGroup
		for _, device := range devices_v1 {
			closing.Add(1)
			go func() {
				defer closing.Done()
				device.Close()
			}()
		}
		for _, device := range devices_v2 {
			closing.Add(1)
			go func() {
				defer closing.Done()
				device.Close()
			}()
		}
		closing.Wait()
	}()

	discover := func(ip, hostname string) (retry bool) {
		exists := false
		if dev, found := devices_v1[hostname]; found {
			exists = true

			// Update the device in case of IP change.
			dev.SetNextIP(ip)
		}
		if dev, found := devices_v2[hostname]; found {
			exists = true

			// Update the device in case of IP change.
			dev.SetNextIP(ip)
		}

		if !exists {
			device_v1, device_v2, retry := handleDiscovery(ctx, ip, hostname, client)
			if retry {
				return true
			}

			// Devices are tracked by mDNS hostname here, as that is all a
			// discovery entry carries. The Woodhouse device ID is derived from
			// the MAC address instead.
			if device_v1 != nil {
				devices_v1[hostname] = device_v1
			}
			if device_v2 != nil {
				devices_v2[hostname] = device_v2
			}
		}

		return false
	}

	retryList := make(map[string]string) // key=hostname, value=ip
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil

		case <-ticker.C:
			for hostname, ip := range retryList {
				// Each attempt can take a while; stop promptly on shutdown.
				if ctx.Err() != nil {
					break
				}
				log.Infof("retrying connection to %s at %s", hostname, ip)
				if !discover(ip, hostname) {
					delete(retryList, hostname)
				}
			}

		case entry := <-entries:
			if entry != nil {
				ip := ""
				if len(entry.AddrIPv4) > 0 {
					ip = entry.AddrIPv4[0].String()
				}
				hostname := strings.TrimSuffix(entry.HostName, ".local.")

				log.Infof("trying connection to %s at %s", hostname, ip)
				if discover(ip, hostname) {
					retryList[hostname] = ip
				}
			}
		}
	}
}

const (
	// browseTime is how long one browse lasts. Browse does not resend its
	// query, so browsing again is what makes devices answer again.
	browseTime = time.Minute

	// After a failed browse, wait minBrowseRetry, doubling up to
	// maxBrowseRetry while it keeps failing.
	minBrowseRetry = 5 * time.Second
	maxBrowseRetry = 5 * time.Minute
)

// browseLoop calls browse until ctx is cancelled. A browse that fails is
// retried after a wait that doubles from minRetry up to maxRetry, so that an
// mDNS socket that cannot be opened does not spin; a browse that succeeds
// resets the wait.
func browseLoop(ctx context.Context, browse func(context.Context) error, minRetry, maxRetry time.Duration) {
	wait := minRetry
	for ctx.Err() == nil {
		if err := browse(ctx); err != nil {
			log.Errorf("failed to discover devices: %s (retrying in %s)", err, wait)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, maxRetry)
			continue
		}
		wait = minRetry
	}
}

// browseOnce browses for _http._tcp services for browseTime and sends what it
// finds to entries.
func browseOnce(ctx context.Context, entries chan<- *zeroconf.ServiceEntry) error {
	ctx, cancel := context.WithTimeout(ctx, browseTime)
	defer cancel()

	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return fmt.Errorf("start mDNS: %w", err)
	}
	ch := make(chan *zeroconf.ServiceEntry, 5)
	if err := resolver.Browse(ctx, "_http._tcp", ".local", ch); err != nil {
		return fmt.Errorf("browse: %w", err)
	}
	// Browse closes ch when ctx ends, or earlier if its sockets fail.
	for entry := range ch {
		select {
		case entries <- entry:
		case <-ctx.Done():
		}
	}
	if ctx.Err() == nil {
		return errors.New("browse ended early")
	}
	return nil
}

func handleDiscovery(ctx context.Context, ip, hostname string, client *bridges.Bridge) (device_v1 shelly_v1.Device, device_v2 shelly_v2.Device, retry bool) {
	// Gen 1 Device API - https://shelly-api-docs.shelly.cloud/gen1
	if strings.Contains(hostname, "shelly") {
		rest := shelly_v1.NewRest(ip)
		settings, err := rest.GetSettings(ctx)
		if err != nil {
			log.Errorf("failed to get settings for %s: %s", ip, err)
			return nil, nil, true
		}

		log.Infof("discovered v1 %s at http://%s (name: %s, type: %s)", hostname, ip, settings.Name, settings.Device.Type)

		return shelly_v1.Generate(settings.Device.Type, hostname, settings.Device.Mac, ip, client), nil, false
	}

	// Gen 2 Device API - https://shelly-api-docs.shelly.cloud/gen2
	if strings.Contains(hostname, "ShellyPlus") {
		rest := shelly_v2.Rest{IP: ip}
		info, err := rest.GetShelly(ctx)
		if err != nil {
			log.Errorf("failed to get shelly info for %s: %s", ip, err)
			return nil, nil, true
		}

		log.Infof("discovered v2 %s at http://%s (name: %s, app: %s)", hostname, ip, info.Name, info.App)

		return nil, shelly_v2.Generate(info.App, hostname, info.MAC, ip, info.Name, client), false
	}

	log.Warnf("other thing %s at http://%s", hostname, ip)

	return nil, nil, false
}
