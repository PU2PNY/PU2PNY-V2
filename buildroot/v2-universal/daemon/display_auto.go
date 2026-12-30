package main

import (
	"os"
	"time"
)

// autoDetectDisplay saves the owner the trouble of choosing the screen. It runs once after
// each power-on, when the radio is up:
// nothing chosen yet: it looks for a Nextion on the MMDVM board, then for an OLED. What the
// owner saved is never changed; for a wrong layout there is the button "Detectar e aplicar".
func autoDetectDisplay() {
	if _, err := os.Stat(displayConfigPath()); err == nil {
		return
	}
	for i := 0; i < 60; i++ { // the radio only starts after the first protocol is saved
		if nxHostOn() && radioBusy.Load() == 0 {
			break
		}
		time.Sleep(10 * time.Second)
	}
	time.Sleep(8 * time.Second)
	for i := 0; i < 30; i++ { // questions to the screen must not disturb a conversation
		liveMu.Lock()
		talking := liveActive != nil
		liveMu.Unlock()
		if !talking {
			break
		}
		time.Sleep(10 * time.Second)
	}
	_, err := os.Stat(displayConfigPath())
	d, change := chooseDisplay(loadDisplayConfig(), err != nil, probeModemNextion, func() bool {
		o, _ := detectDisplays()["oled"].(map[string]any)
		found, _ := o["detected"].(bool)
		return found
	})
	if !change || saveDisplayConfig(d) != nil {
		return
	}
	netLog("tela identificada sozinha: %s, layout %d", d.Type, d.Layout)
	applyDisplay(d)
}

func chooseDisplay(d DisplayConfig, untouched bool, nextion func() nextionInfo, oled func() bool) (DisplayConfig, bool) {
	if !untouched {
		return d, false
	}
	nx := nextion()
	switch {
	case nx.Found && nx.HasPage:
		d.Type, d.ScreenType, d.Enabled = "nextion", "nextion", true
		d.Connection, d.Port, d.Speed, d.Layout = "modem", "modem", 9600, nx.Layout
		d.UseNextionDrv = nx.Layout == 3
		return d, true
	case untouched && !nx.Found && oled():
		d.Type, d.ScreenType, d.Enabled, d.Connection = "oled", "oled", true, "i2c"
		return d, true
	}
	return d, false
}
