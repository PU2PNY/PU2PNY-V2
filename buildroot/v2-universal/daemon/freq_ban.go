package main

import "strings"

// The firmware of the MMDVM_HS family refuses the amateur satellite segments (BAN1 and BAN2 in
// IO.h of juribeparada/MMDVM_HS). It answers NAK to SET_FREQ and MMDVM-Host ends, so the radio
// stays off in every mode, whatever the access (public, semi or private).

// The person is free to choose: the panel warns and suggests, and nothing is blocked.

const freqRefusedMsg = "A placa MMDVM não aceita de 435.000 a 438.000 MHz nem de 145.800 a 146.000 MHz: são faixas de satélite. Use outra, por exemplo 438.800."

func satelliteFreq(hz int64) bool {
	return hz >= 145800000 && hz <= 146000000 || hz >= 435000000 && hz <= 438000000
}

func inSatellite(c Config) bool {
	return satelliteFreq(c.RXHz+int64(c.RXOffset)) || satelliteFreq(c.TXHz+int64(c.TXOffset))
}

// boardRefusesSatellite is true only for a board known to have that firmware. A hotspot already
// on the air inside the segment has a firmware without the limit.
func boardRefusesSatellite(c Config) bool {
	fw := strings.ToLower(readFile(modemFWCacheFile) + "\n" + readFile(radioHostLog))
	for _, s := range []string{"mmdvm_hs", "adf7021", "zumspot", "nano_hotspot", "nano_dv", "skybridge"} {
		if strings.Contains(fw, s) {
			return !(inSatellite(c) && radioHostUp() && !radioRefusedFreq(c))
		}
	}
	return false
}

// radioRefusedFreq is true when the radio stopped because the board refused the frequency.
func radioRefusedFreq(c Config) bool {
	return inSatellite(c) && strings.Contains(radioLastError(), "NAK to the SET_FREQ")
}
