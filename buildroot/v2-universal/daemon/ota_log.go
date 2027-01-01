package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Update log kept across restarts. It records the state of the hotspot before an update,
// each step or error, and the state after the restart. It goes into the full report.

const updateLogMax = 48 * 1024

type otaPending struct {
	From string `json:"from"`
	To   string `json:"to"`
}

var updateLogMu sync.Mutex

func updateLogPath() string     { return setupStatePath("update-log.txt") }
func updatePendingPath() string { return setupStatePath("update-pending.json") }

func shortVersion(v string) string { return strings.TrimPrefix(strings.TrimSpace(v), "v2-universal-") }

func otaLog(format string, a ...any) {
	updateLogMu.Lock()
	defer updateLogMu.Unlock()
	line := time.Now().Format("2006-01-02 15:04:05") + "  " + strings.TrimRight(fmt.Sprintf(format, a...), "\n") + "\n"
	note("OK", "atualização: %s", line[21:])
	old := readFile(updateLogPath())
	if len(old)+len(line) > updateLogMax {
		old = old[len(old)-updateLogMax/2:]
		if i := strings.IndexByte(old, '\n'); i >= 0 {
			old = old[i+1:]
		}
	}
	_ = writeSetupState("update-log.txt", []byte(old+line))
}

func freeMB(path string) int {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return -1
	}
	return int(uint64(st.Bavail) * uint64(st.Bsize) >> 20)
}

func otaSnapshot() string {
	c := loadConfig()
	used, total := memoryMB()
	online := internetUp()
	l := linkSnapshot(c, online)
	yes := func(b bool) string {
		if b {
			return "ok"
		}
		return "parado"
	}
	gw := gatewayProcessForProtocol(c.Protocol, c.NetworkKind)
	return fmt.Sprintf("versão=%s modo=%s servidor=%v (%v %v) rádio=%s gateway=%s tela=%s internet=%v memória=%d/%dMB livre_no_cartão=%dMB temperatura=%.0fC ligado_há=%ds",
		shortVersion(currentVersion()), nonEmpty(c.Protocol, "-"), l["server"], l["state"], l["reason"],
		yes(procAlive("MMDVM-Host")), yes(gw == "" || procAlive(gw)), yes(loadDisplayConfig().Type == "none" || procAlive("MMDVM-Display")),
		online, used, total, freeMB("/"), temperatureC(), uptimeSec())
}

func markUpdatePending(from, to string) {
	b, _ := json.Marshal(otaPending{From: from, To: to})
	_ = writeSetupState("update-pending.json", b)
}

// finishUpdateLog runs once after a restart that followed an update.
func finishUpdateLog(settle time.Duration) {
	b, err := os.ReadFile(updatePendingPath())
	if err != nil {
		return
	}
	var p otaPending
	_ = json.Unmarshal(b, &p)
	_ = os.Remove(updatePendingPath())
	if cur := currentVersion(); cur == p.To {
		otaLog("REINICIOU na versão nova %s", shortVersion(cur))
	} else {
		otaLog("ERRO: reiniciou na versão %s, mas a esperada era %s", shortVersion(cur), shortVersion(p.To))
	}
	time.Sleep(settle) // radio, Wi-Fi and server need some time
	otaLog("DEPOIS  %s", otaSnapshot())
	if !procAlive("MMDVM-Host") && loadConfig().Callsign != "" {
		otaLog("AVISO: o rádio não ligou depois da atualização. Fim do registro do rádio:\n%s", tailLines("/var/log/mmdvmhost.log", 12))
	}
}
