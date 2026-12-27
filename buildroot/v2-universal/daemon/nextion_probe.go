package main

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Finds a Nextion wired to the MMDVM board. MMDVM-Host owns the serial port, so the
// questions go through it (host/display-in) and the answers come back in
// host/display-out. The model tells the size; the layout is found by asking for the
// "status" object that only exists in the ON7LDS L3 screens.

type nextionInfo struct {
	Found   bool   `json:"found"`
	Model   string `json:"model,omitempty"`
	Size    string `json:"size,omitempty"`
	Layout  int    `json:"layout"`
	HasPage bool   `json:"has_page"`
	Message string `json:"message"`
}

var (
	nxModelRx  = regexp.MustCompile(`^(?:NX|TJC)(\d{2})(\d{2})[A-Z](\d{2})(\d)`)
	nxReplyMu  sync.Mutex
	nxReplyCh  chan []byte
	nxProbeMu  sync.Mutex
	nxWait     = 900 * time.Millisecond
	nxSend     = func(frame []byte) { mqttPublish("host/display-in", frame) }
	nxHostOn   = func() bool { return procAlive("MMDVM-Host") }
	nxFrameEnd = []byte{0xFF, 0xFF, 0xFF}
)

func noteNextionReply(b []byte) {
	nxReplyMu.Lock()
	defer nxReplyMu.Unlock()
	if nxReplyCh != nil {
		select {
		case nxReplyCh <- append([]byte(nil), b...):
		default:
		}
	}
}

// ask sends one command and returns the first frame accepted by want.
func nxAsk(ch chan []byte, cmd string, want func([]byte) bool) []byte {
	for len(ch) > 0 {
		<-ch
	}
	nxSend(nextionFrame(cmd))
	var buf []byte
	limit := time.After(nxWait)
	for {
		select {
		case b := <-ch:
			buf = append(buf, b...)
			for {
				i := bytes.Index(buf, nxFrameEnd)
				if i < 0 {
					break
				}
				f := buf[:i]
				buf = buf[i+3:]
				if len(f) > 0 && want(f) {
					return f
				}
			}
		case <-limit:
			return nil
		}
	}
}

func nxSize(model string) string {
	m := nxModelRx.FindStringSubmatch(model)
	if m == nil {
		return ""
	}
	res := map[string]string{"3224": "320x240", "4024": "400x240", "4827": "480x272", "4832": "480x320", "8048": "800x480", "1060": "1024x600"}[m[1]+m[2]]
	inch := strings.TrimPrefix(m[3], "0") + "," + m[4]
	return strings.TrimSpace(inch + "\" " + res)
}

func probeModemNextion() nextionInfo {
	nxProbeMu.Lock()
	defer nxProbeMu.Unlock()
	if !nxHostOn() {
		return nextionInfo{Message: "Para procurar a Nextion ligada na placa MMDVM, ative antes um modo em Protocolos."}
	}
	ch := make(chan []byte, 32)
	nxReplyMu.Lock()
	nxReplyCh = ch
	nxReplyMu.Unlock()
	defer func() {
		nxReplyMu.Lock()
		nxReplyCh = nil
		nxReplyMu.Unlock()
	}()

	isID := func(f []byte) bool { return bytes.Contains(f, []byte("comok")) }
	var id []byte
	nxSend(nxFrameEnd) // clears a half-typed command
	for i := 0; i < 3 && id == nil; i++ {
		id = nxAsk(ch, "connect", isID)
	}
	if id == nil {
		return nextionInfo{Message: "Nenhuma Nextion respondeu na placa MMDVM. Confira os 4 fios e se TX e RX não estão trocados."}
	}
	out := nextionInfo{Found: true, Layout: 2}
	// comok <touch>,<reserved>,<model>,<firmware>,<mcu>,<serial>,<flash>
	if f := strings.Split(string(id[bytes.Index(id, []byte("comok")):]), ","); len(f) > 2 {
		out.Model = strings.TrimSpace(f[2])
		out.Size = nxSize(out.Model)
	}
	// bkcmd=3 makes the screen answer success (0x01) and failure (0x03, 0x1A...).
	nxSend(nextionFrame("bkcmd=3"))
	time.Sleep(nxWait / 6)
	page := nxAsk(ch, "page MMDVM", func(f []byte) bool {
		return len(f) == 1 && (f[0] == 0x01 || f[0] == 0x03 || f[0] == 0x1A || f[0] == 0x00)
	})
	out.HasPage = len(page) == 1 && page[0] == 0x01
	st := nxAsk(ch, "get MMDVM.status.val", func(f []byte) bool { return f[0] == 0x71 || (len(f) == 1 && f[0] == 0x1A) })
	if len(st) > 0 && st[0] == 0x71 {
		out.Layout, out.HasPage = 3, true
	}
	nxSend(nextionFrame("bkcmd=0"))
	name := strings.TrimSpace("Nextion " + nonEmpty(out.Size, out.Model))
	switch {
	case !out.HasPage:
		out.Message = "Achei a " + name + ", mas ela não tem o desenho MMDVM gravado. Grave nela um arquivo de tela (.tft) para MMDVM, por exemplo o ON7LDS L3."
	case out.Layout == 3:
		out.Message = "Achei a " + name + " com o desenho ON7LDS L3."
	default:
		out.Message = "Achei a " + name + " com um desenho MMDVM simples."
	}
	return out
}
