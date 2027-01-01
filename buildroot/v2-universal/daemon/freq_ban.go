package main

import "strings"

// The firmware of the MMDVM_HS family refuses the amateur satellite segments (BAN1 and BAN2 in
// IO.h of juribeparada/MMDVM_HS). It answers NAK to SET_FREQ and MMDVM-Host ends, so the radio
// stays off in every mode, whatever the access (public, semi or private).

const freqRefusedMsg = "A placa MMDVM não aceita de 435.000 a 438.000 MHz nem de 145.800 a 146.000 MHz: são faixas de satélite. Use outra, por exemplo 438.800."

func satelliteFreq(hz int64) bool {
	return hz >= 145800000 && hz <= 146000000 || hz >= 435000000 && hz <= 438000000
}

// boardRefusesSatellite is true only for a board known to have that firmware.
func boardRefusesSatellite() bool {
	fw := strings.ToLower(readFile(modemFWCacheFile) + "\n" + readFile(radioHostLog))
	for _, s := range []string{"mmdvm_hs", "adf7021", "zumspot", "nano_hotspot", "nano_dv", "skybridge"} {
		if strings.Contains(fw, s) {
			return true
		}
	}
	return false
}

// refusedFreq says why the board will not take these frequencies, or "". A hotspot already on
// the air inside the segment has a firmware without the limit, and is left alone.
func refusedFreq(c Config, rx, tx int64) string {
	bad := func(rx, tx int64) bool {
		return satelliteFreq(rx+int64(c.RXOffset)) || satelliteFreq(tx+int64(c.TXOffset))
	}
	if !bad(rx, tx) || !boardRefusesSatellite() || bad(c.RXHz, c.TXHz) && radioHostUp() {
		return ""
	}
	return freqRefusedMsg
}

// radioRefusedFreq is true when the radio stopped because the board refused the frequency.
func radioRefusedFreq(c Config) bool {
	return strings.Contains(radioLastError(), "NAK to the SET_FREQ") &&
		(satelliteFreq(c.RXHz+int64(c.RXOffset)) || satelliteFreq(c.TXHz+int64(c.TXOffset)))
}
