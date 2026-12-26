package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Hourly Time Announcement ("Hora Cheia") and RF Poweroff executor for PU2PNY-V2 Universal.
// - At minute :00 of every hour (when clock is synced and radio is idle):
//   * D-Star: streams authentic D-Star DSVT AMBE frames from bundled TIME_en_GB.ambe/indx
//     ("It is <hour> O'Clock") to local MMDVM-Host Homebrew UDP port (127.0.0.1:20011).
//   * All modes: MMDVM-Host [CW Id] Enable=1, Time=60 also provides hourly station CW ID.
// - Owner-authorized RF Poweroff: stops radio cleanly, syncs storage, and powers off the Pi.

var (
	rfPoweroffMu   sync.Mutex
	rfPoweroffSent bool
	hourlyLastHour = -1
)

func triggerRFPoweroff(call, cmd string) {
	rfPoweroffMu.Lock()
	if rfPoweroffSent {
		rfPoweroffMu.Unlock()
		return
	}
	rfPoweroffSent = true
	rfPoweroffMu.Unlock()

	fmt.Printf("pu2pnyd: RF poweroff authorized by %s (cmd=%s) — shutting down hotspot\n", call, cmd)
	time.Sleep(1500 * time.Millisecond)
	_, _ = run(10*time.Second, "/usr/local/sbin/pu2pny-radio", "stop")
	_, _ = run(3*time.Second, "sync")
	_, _ = run(5*time.Second, "poweroff")
}

type ambeWord struct {
	start  int
	length int
}

func loadAMBEIndex(path string) map[string]ambeWord {
	out := map[string]ambeWord{}
	for _, line := range strings.Split(readFile(path), "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 3 {
			continue
		}
		st, e1 := strconv.Atoi(f[1])
		ln, e2 := strconv.Atoi(f[2])
		if e1 == nil && e2 == nil && st >= 0 && ln > 0 {
			out[f[0]] = ambeWord{start: st, length: ln}
		}
	}
	return out
}

func hourWordsForTime(hour24 int) []string {
	switch hour24 {
	case 0:
		return []string{"It_is", "midnight"}
	case 12:
		return []string{"It_is", "midday"}
	}
	h12 := hour24 % 12
	if h12 == 0 {
		h12 = 12
	}
	names := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"}
	ampm := "AM"
	if hour24 >= 12 {
		ampm = "PM"
	}
	return []string{"It_is", names[h12], "O_Clock", ampm}
}

func pad8(s string) []byte {
	s = strings.ToUpper(strings.TrimSpace(s))
	b := []byte("        ")
	for i := 0; i < len(s) && i < 8; i++ {
		b[i] = s[i]
	}
	return b
}

func dstarHeaderCRC(hdr []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range hdr {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = (crc >> 1) ^ 0x8408
			} else {
				crc >>= 1
			}
		}
	}
	return ^crc
}

// playDStarHourlyAMBE streams official TIME_en_GB.ambe voice frames over D-Star Homebrew UDP
// directly into MMDVM-Host (127.0.0.1:20011) when the hotspot is idle at top-of-the-hour.
func playDStarHourlyAMBE(c Config, hour24 int) error {
	audioDir := "/etc/pu2pny/audio/dstar"
	idx := loadAMBEIndex(filepath.Join(audioDir, "TIME_en_GB.indx"))
	ambe, err := os.ReadFile(filepath.Join(audioDir, "TIME_en_GB.ambe"))
	if err != nil || len(idx) == 0 {
		return fmt.Errorf("dstar time audio missing")
	}
	words := hourWordsForTime(hour24)
	var frames [][]byte
	for _, w := range words {
		ent, ok := idx[w]
		if !ok {
			continue
		}
		for f := ent.start; f < ent.start+ent.length; f++ {
			off := f * 9
			if off+9 <= len(ambe) {
				frames = append(frames, ambe[off:off+9])
			}
		}
	}
	if len(frames) == 0 {
		return fmt.Errorf("no AMBE frames for hour %d", hour24)
	}

	conn, err := net.DialTimeout("udp", "127.0.0.1:20011", 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()

	mod := nonEmpty(c.DStarLocalMod, "B")
	cs := nonEmpty(c.Callsign, "PU2PNY")
	rpt1 := pad8(cs)
	rpt1[7] = mod[0]
	rpt2 := pad8(cs)
	rpt2[7] = 'G'
	myCall := pad8(cs)
	streamID := uint16(time.Now().Unix() & 0xFFFF)

	// 56-byte DSVT Header packet
	hdr := make([]byte, 56)
	copy(hdr[0:4], "DSVT")
	hdr[4] = 0x10 // header
	hdr[8] = 0x20 // voice
	hdr[12] = byte(streamID >> 8)
	hdr[13] = byte(streamID)
	hdr[14] = 0x80 // header seq
	copy(hdr[18:26], rpt2)
	copy(hdr[26:34], rpt1)
	copy(hdr[34:42], pad8("CQCQCQ"))
	copy(hdr[42:50], myCall)
	copy(hdr[50:54], []byte("TIME"))
	crc := dstarHeaderCRC(hdr[15:54])
	hdr[54] = byte(crc)
	hdr[55] = byte(crc >> 8)
	_, _ = conn.Write(hdr)
	time.Sleep(20 * time.Millisecond)

	// 27-byte DSVT Voice frames (every 20 ms)
	syncBytes := []byte{0x55, 0x2D, 0x16}
	slowIdle := []byte{0x16, 0x29, 0xF5}
	for i, fr := range frames {
		pkt := make([]byte, 27)
		copy(pkt[0:4], "DSVT")
		pkt[4] = 0x20 // voice
		pkt[8] = 0x20
		pkt[12] = byte(streamID >> 8)
		pkt[13] = byte(streamID)
		seq := byte(i % 21)
		if i == len(frames)-1 {
			seq |= 0x40 // last frame EOT
		}
		pkt[14] = seq
		copy(pkt[15:24], fr)
		if i%21 == 0 {
			copy(pkt[24:27], syncBytes)
		} else {
			copy(pkt[24:27], slowIdle)
		}
		_, _ = conn.Write(pkt)
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func startHourlyVoiceAnnouncer() {
	for {
		time.Sleep(15 * time.Second)
		now := time.Now()
		if now.Year() < 2025 {
			continue
		}
		if now.Minute() != 0 || now.Hour() == hourlyLastHour {
			continue
		}
		liveMu.Lock()
		busy := liveActive != nil
		liveMu.Unlock()
		if busy || !procAlive("MMDVM-Host") {
			continue
		}
		hourlyLastHour = now.Hour()
		c := loadConfig()
		if strings.EqualFold(c.Protocol, "DSTAR") {
			_ = playDStarHourlyAMBE(c, now.Hour())
		}
	}
}
