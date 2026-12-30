package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Hourly announcements and RF poweroff executor.
//   - Voice ("São quinze horas"): D-Star only, the only mode with an official set of time
//     recordings. It enters by the G2 port of dstargateway, like the DGWTimeServer of the
//     same project, so it goes to the radio and never to the reflector.
//   - Morse callsign: every mode, made by MMDVM-Host ([CW Id]).
// The operator turns each one off in Expert (voice_settings.go).

var (
	rfPoweroffMu   sync.Mutex
	rfPoweroffSent bool
	hourlyLastHour = -1
	hourSpeaking   atomic.Int64 // unix time until which our own announcement is on the air
	g2VoiceAddr    = "127.0.0.1:40000"
	timeAudioDir   = "/etc/pu2pny/audio/dstar"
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
	radioOff.Store(true)
	_, _ = run(10*time.Second, radioScript, "stop")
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

// timeAudioLang is the recording used to tell the time; not every language has one.
func timeAudioLang(lang string) string {
	switch lang {
	case "pt_PT", "en_US", "fr_FR", "de_DE", "se_SE":
		return lang
	}
	return "en_GB"
}

var hourNames = map[string][]string{
	"pt_PT": {"meia-noite", "uma", "duas", "tres", "quatro", "cinco", "seis", "sete", "oito", "nove", "dez", "onze", "meio-dia", "treze", "catorze", "quinze", "dezasseis", "dezassete", "dezoito", "dezanove", "vinte", "vinte-e-uma", "vinte-e-duas", "vinte-e-tres"},
	"en_GB": {"midnight", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "midday"},
	"fr_FR": {"minuit", "une", "deux", "trois", "quatre", "cinq", "six", "sept", "huit", "neuf", "dix", "onze", "midi"},
	"de_DE": {"null", "ein", "zwei", "drei", "vier", "fuenf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwoelf", "dreizehn", "vierzehn", "fuenfzehn", "sechzehn", "siebzehn", "achtzehn", "neunzehn", "zwanzig", "einundzwanzig", "zweiundzwanzig", "dreiundzwanzig"},
	"se_SE": {"noll", "ett", "tva", "tre", "fyra", "fem", "sex", "sju", "atta", "nio", "tio", "elva", "tolv"},
}

func hourWords(lang string, h int) []string {
	h12 := h
	if h > 12 {
		h12 = h - 12
	}
	switch lang {
	case "pt_PT":
		n := hourNames[lang][h]
		switch h {
		case 0, 12:
			return []string{"E", n}
		case 1:
			return []string{"E", n, "hora"}
		}
		return []string{"Sao", n, "horas"}
	case "fr_FR":
		w := []string{"il_est", hourNames[lang][h12]}
		if h == 0 || h == 12 {
			return w
		}
		if h12 == 1 {
			return append(w, "heure")
		}
		return append(w, "heures")
	case "de_DE":
		return []string{"Es_ist", hourNames[lang][h], "Uhr"}
	case "se_SE":
		return []string{"Klockan_ar", hourNames[lang][h12]}
	}
	w := []string{"It_is", hourNames["en_GB"][h12]}
	if h == 0 || h == 12 {
		return w
	}
	if h > 12 {
		return append(w, "O_Clock", "PM")
	}
	return append(w, "O_Clock", "AM")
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

// timeFrames joins the recordings of the words, with a short silence at both ends.
func timeFrames(lang string, hour24 int) ([][]byte, error) {
	base := filepath.Join(timeAudioDir, "TIME_"+lang)
	idx := loadAMBEIndex(base + ".indx")
	ambe, err := os.ReadFile(base + ".ambe")
	if err != nil {
		return nil, err
	}
	ambe = []byte(strings.TrimPrefix(string(ambe), "AMBE"))
	silence := []byte{0x9E, 0x8D, 0x32, 0x88, 0x26, 0x1A, 0x3F, 0x61, 0xE8}
	var frames [][]byte
	pause := func(n int) {
		for i := 0; i < n; i++ {
			frames = append(frames, silence)
		}
	}
	pause(10)
	for _, w := range hourWords(lang, hour24) {
		e, ok := idx[w]
		if !ok || (e.start+e.length)*9 > len(ambe) {
			return nil, fmt.Errorf("falta a palavra %q em %s", w, lang)
		}
		for f := e.start; f < e.start+e.length; f++ {
			frames = append(frames, ambe[f*9:f*9+9])
		}
	}
	pause(10)
	return frames, nil
}

// g2Packet starts a DSVT packet as dstargateway expects it on its G2 port.
func g2Packet(size int, kind byte, id uint16) []byte {
	p := make([]byte, size)
	copy(p, "DSVT")
	p[4], p[6], p[7], p[8] = kind, 0x15, 0x09, 0x20
	p[10], p[11] = 0x02, 0x01
	p[12], p[13] = byte(id>>8), byte(id)
	return p
}

func speakTimeDStar(c Config, lang string, hour24 int) error {
	frames, err := timeFrames(lang, hour24)
	if err != nil {
		return err
	}
	conn, err := net.Dial("udp", g2VoiceAddr)
	if err != nil {
		return err
	}
	defer conn.Close()

	cs := nonEmpty(c.Callsign, "PU2PNY")
	id := uint16(time.Now().UnixNano()/1000) | 1
	hourSpeaking.Store(time.Now().Unix() + int64(len(frames)/50) + 3)

	hdr := g2Packet(56, 0x10, id)
	hdr[14] = 0x80
	rpt1, rpt2 := pad8(cs), pad8(cs)
	rpt1[7], rpt2[7] = 'G', strings.ToUpper(nonEmpty(c.DStarLocalMod, "B"))[0]
	copy(hdr[18:26], rpt2)
	copy(hdr[26:34], rpt1)
	copy(hdr[34:42], pad8("CQCQCQ"))
	copy(hdr[42:50], pad8(cs))
	copy(hdr[50:54], "HORA")
	crc := dstarHeaderCRC(hdr[15:54])
	hdr[54], hdr[55] = byte(crc), byte(crc>>8)
	for i := 0; i < 3; i++ {
		if _, err := conn.Write(hdr); err != nil {
			return err
		}
	}

	begin := time.Now()
	for i := 0; i <= len(frames); i++ {
		p := g2Packet(27, 0x20, id)
		p[14] = byte(i % 21)
		if i == len(frames) { // end of transmission
			p[14] |= 0x40
			copy(p[15:], []byte{0x55, 0x55, 0x55, 0x55, 0xC8, 0x7A, 0, 0, 0, 0, 0, 0})
		} else {
			copy(p[15:24], frames[i])
			if i%21 == 0 {
				copy(p[24:], []byte{0x55, 0x2D, 0x16})
			} else {
				copy(p[24:], []byte{0x16, 0x29, 0xF5})
			}
		}
		time.Sleep(time.Until(begin.Add(time.Duration(i) * 20 * time.Millisecond)))
		if _, err := conn.Write(p); err != nil {
			return err
		}
	}
	return nil
}

// ownTimeCall tells our own announcement from a real call, so it stays out of the history.
func ownTimeCall(call, ext string) bool {
	return ext == "HORA" && time.Now().Unix() <= hourSpeaking.Load() && strings.EqualFold(call, loadConfig().Callsign)
}

func sayTime() error {
	c := loadConfig()
	now, ok := localNow()
	switch {
	case !strings.EqualFold(c.Protocol, "DSTAR"):
		return fmt.Errorf("a hora falada só existe no D-Star")
	case !procAlive("MMDVM-Host") || !procAlive("dstargateway"):
		return fmt.Errorf("o rádio está desligado")
	case !ok:
		return fmt.Errorf("escolha o fuso horário em Sistema")
	case callActive():
		return fmt.Errorf("tem alguém falando agora")
	}
	return speakTimeDStar(c, timeAudioLang(voiceLang()), now.Hour())
}

func startHourlyVoiceAnnouncer() {
	for {
		time.Sleep(5 * time.Second)
		now, ok := localNow()
		if !ok || now.Year() < 2025 || now.Minute() != 0 || now.Hour() == hourlyLastHour {
			continue
		}
		if loadVoiceSettings().HourOff || !strings.EqualFold(loadConfig().Protocol, "DSTAR") {
			continue
		}
		if sayTime() == nil { // busy: tries again during the first minute
			hourlyLastHour = now.Hour()
		}
	}
}
