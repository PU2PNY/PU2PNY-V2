package main

import (
	"math"
	"strings"
	"sync"
	"time"
)

// The drawing program redraws the whole screen each time it receives the configuration, and
// on the Nextion the temperature too. Sending them every 15 seconds made the screen blink as
// if it had restarted. Now it only receives what changed. What it asks for is still answered.

var (
	feedMu   sync.Mutex
	feedLast string
	feedAt   time.Time
	feedTemp float64
)

const (
	feedTempEvery = 10 * time.Minute
	feedTempStep  = 3.0 // °C
)

// feedScreen sends what the drawing program needs, in the order that makes it draw once.
func feedScreen(c Config, force bool) {
	if screenIsDark() {
		return
	}
	host, addr, temp := buildHostConfigInfoJSONFrom(c), buildAddressesInfoJSON(), temperatureC()
	key := string(host) + string(addr)
	feedMu.Lock()
	changed := force || key != feedLast
	warm := !changed && time.Since(feedAt) >= feedTempEvery && math.Abs(temp-feedTemp) >= feedTempStep && !callActive()
	if changed || warm {
		feedLast, feedAt, feedTemp = key, time.Now(), temp
	}
	feedMu.Unlock()
	nextion := hasNextion(loadDisplayConfig())
	switch {
	case changed && nextion:
		mqttPublish("info/json", addr)
		mqttPublish("info/json", host)
		// Each page takes more than a second by the 9600 bps wire: the temperature goes later.
		goAside(func() {
			time.Sleep(feedPause)
			if !screenIsDark() {
				mqttPublish("info/json", buildCPUInfoJSON())
			}
		})
	case changed:
		mqttPublish("info/json", addr)
		mqttPublish("info/json", buildCPUInfoJSON())
		mqttPublish("info/json", host) // this one draws, with everything already there
	case warm:
		mqttPublish("info/json", buildCPUInfoJSON())
		if !nextion {
			mqttPublish("info/json", host)
		}
	}
}

var feedPause = 6 * time.Second

func publishDisplayInfoMQTT() { feedScreen(loadConfig(), true) }

func handleDisplayInfoCommand(cmd string) {
	if screenIsDark() {
		return
	}
	switch lc := strings.ToLower(strings.TrimSpace(cmd)); {
	case lc == "addresses": // asked every 15 s, and does not redraw when it is the same
		mqttPublish("info/json", buildAddressesInfoJSON())
	case lc == "cpu":
		mqttPublish("info/json", buildCPUInfoJSON())
	case strings.HasPrefix(lc, "config"), strings.Contains(lc, "mmdvm"): // only until it is answered
		feedScreen(loadConfig(), true)
	}
}

// An OLED already found is not searched again while it is being drawn: the
// search touches every address, also the one of the OLED that is being drawn.
var (
	dispSeenMu sync.Mutex
	dispSeen   map[string]any
)

func displaysNow(force bool) map[string]any {
	dispSeenMu.Lock()
	defer dispSeenMu.Unlock()
	if !force && dispSeen != nil && procAlive("MMDVM-Display") {
		cp := map[string]any{}
		for k, v := range dispSeen {
			cp[k] = v
		}
		return cp
	}
	m := detectDisplays()
	if o, _ := m["oled"].(map[string]any); o != nil && o["detected"] == true {
		dispSeen = map[string]any{}
		for k, v := range m {
			dispSeen[k] = v
		}
	} else {
		dispSeen = nil
	}
	return m
}
