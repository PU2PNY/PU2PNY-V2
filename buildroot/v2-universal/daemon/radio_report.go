package main

import (
	"fmt"
	"strings"
)

// radioReport answers the first questions about "no audio": how the radio is set up, and
// whether the board ever heard the person's radio.
func radioReport(c Config) string {
	var b strings.Builder
	rx, tx := c.RXHz, c.TXHz
	if tx == 0 {
		tx = rx
	}
	fmt.Fprintf(&b, "[rádio]\nmodo=%s servidor=%s duplex=%v\nRX=%d TX=%d ajuste_RX=%d ajuste_TX=%d\n", c.Protocol, c.ServerName, effectiveDuplex(c), rx, tx, c.RXOffset, c.TXOffset)
	fmt.Fprintf(&b, "nível_RX=%d nível_TX=%d potência=%d inverte_TX=%d inverte_RX=%d inverte_PTT=%d\n", c.RXLevel, c.TXLevel, c.RFLevel, c.TXInvert, c.RXInvert, c.PTTInvert)
	fmt.Fprintf(&b, "quem_pode_usar=%s id_dmr=%s color_code=%d slot=%s módulo_dstar=%s\n\n", accessMode(c), c.DMRID, c.ColorCode, c.DMRSlot, c.DStarLocalMod)

	hist.mu.Lock()
	hist.fixClockLocked()
	hist.trimDayLocked()
	rf, net := 0, 0
	var last []string
	for i := len(hist.day) - 1; i >= 0; i-- {
		r := hist.day[i]
		from := "rede"
		if r.Dir == "RF" {
			from = "rádio"
			rf++
		} else {
			net++
		}
		if len(last) < 20 {
			last = append(last, fmt.Sprintf("%s %s %s %s %.1fs BER=%.1f RSSI=%d perda=%.0f", r.TS, from, r.Mode, r.Call, r.Duration, r.BER, r.RSSI, r.Loss))
		}
	}
	hist.mu.Unlock()
	fmt.Fprintf(&b, "[transmissões nas últimas 24 horas]\nouvidas do rádio pela placa: %d\nrecebidas da rede: %d\n%s\n\n", rf, net, strings.Join(last, "\n"))
	return b.String()
}
