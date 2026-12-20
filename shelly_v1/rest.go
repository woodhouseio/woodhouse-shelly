package shelly_v1

import (
	"context"
	"encoding/json"
	"io/ioutil"
	"net/http"
	"time"

	"github.com/jimjibone/log"
)

// restClient is used for all REST requests. The timeout keeps an unreachable
// device from blocking discovery, and so shutdown, for the OS connect timeout.
var restClient = &http.Client{Timeout: 10 * time.Second}

type Rest struct {
	ip          string
	minBackoff  time.Duration
	maxBackoff  time.Duration
	lastBackoff time.Duration
}

func NewRest(ip string) *Rest {
	return &Rest{
		ip:          ip,
		minBackoff:  time.Second,
		maxBackoff:  32 * time.Second,
		lastBackoff: 0,
	}
}

func (r *Rest) SetIP(ip string) {
	r.ip = ip
}

func (r *Rest) GetShelly(ctx context.Context) (Shelly, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+r.ip+"/shelly", nil)
	if err != nil {
		return Shelly{}, err
	}
	res, err := restClient.Do(req)
	if err != nil {
		return Shelly{}, err
	}

	body, err := ioutil.ReadAll(res.Body)
	if err != nil {
		return Shelly{}, err
	}
	res.Body.Close()

	var msg Shelly
	err = json.Unmarshal(body, &msg)
	if err != nil {
		return Shelly{}, err
	}
	return msg, nil
}

func (r *Rest) GetStatus(ctx context.Context) (DeviceStatus, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+r.ip+"/status", nil)
	if err != nil {
		return DeviceStatus{}, err
	}
	res, err := restClient.Do(req)
	if err != nil {
		return DeviceStatus{}, err
	}

	body, err := ioutil.ReadAll(res.Body)
	if err != nil {
		return DeviceStatus{}, err
	}
	res.Body.Close()

	var devicestatus DeviceStatus
	err = json.Unmarshal(body, &devicestatus)
	if err != nil {
		return DeviceStatus{}, err
	}
	return devicestatus, nil
}

func (r *Rest) GetSettings(ctx context.Context) (DeviceSettings, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+r.ip+"/settings", nil)
	if err != nil {
		return DeviceSettings{}, err
	}
	res, err := restClient.Do(req)
	if err != nil {
		return DeviceSettings{}, err
	}

	body, err := ioutil.ReadAll(res.Body)
	if err != nil {
		return DeviceSettings{}, err
	}
	res.Body.Close()

	var devicesettings DeviceSettings
	err = json.Unmarshal(body, &devicesettings)
	if err != nil {
		return DeviceSettings{}, err
	}
	return devicesettings, nil
}

func (r *Rest) GetJSON(ctx context.Context, endpoint string, v interface{}) error {
	url := "http://" + r.ip + "/" + endpoint
	// log.Printf("GET %s", url)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	res, err := restClient.Do(req)
	if err != nil {
		return err
	}

	body, err := ioutil.ReadAll(res.Body)
	if err != nil {
		return err
	}
	res.Body.Close()

	err = json.Unmarshal(body, v)
	if err != nil {
		return err
	}
	return nil
}

// Implements an exponential backoff by sleeping the goroutine for an increasing
// amount of time, up to the maxBackoff, unless reset is true when it will
// return the backoff to minBackoff.
func (rest *Rest) Backoff(log *log.Context, ctx context.Context, reset bool) {
	if reset {
		rest.lastBackoff = 0
	} else if rest.lastBackoff == 0 {
		rest.lastBackoff = rest.minBackoff
	} else {
		rest.lastBackoff = rest.lastBackoff * 2
	}
	if rest.lastBackoff < 0 {
		rest.lastBackoff = rest.minBackoff
	}
	if rest.lastBackoff > rest.maxBackoff {
		rest.lastBackoff = rest.maxBackoff
	}
	if rest.lastBackoff > 0 {
		log.Debugf("backoff for %s", rest.lastBackoff)
		timer := time.NewTimer(rest.lastBackoff)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
	}
}
