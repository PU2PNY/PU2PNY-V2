package main

import (
	"context"
	"time"
)

var (
	updateWatchOffline = 3 * time.Second
	updateWatchOnline  = 30 * time.Second
	updateWatchRetry   = 15 * time.Second
)

// startUpdateWatch looks for a new version every time the hotspot gets internet: first
// Wi-Fi setup, each power-on and after an outage. Open panels show the notice at once.
// It never downloads or installs anything by itself.
func startUpdateWatch() {
	checked := false
	for {
		if !internetUp() {
			checked = false
			time.Sleep(updateWatchOffline)
			continue
		}
		if !checked {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			m, err := fetchManifestCached(ctx, true)
			cancel()
			if err != nil {
				time.Sleep(updateWatchRetry)
				continue
			}
			checked = true
			if m.Version != currentVersion() {
				broadcastEvent(map[string]any{"reason": "update", "version": m.Version})
			}
		}
		time.Sleep(updateWatchOnline)
	}
}
