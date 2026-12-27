package main

import (
	"encoding/json"
	"strconv"
	"sync/atomic"
	"time"
)

// runID changes every time the daemon starts, so a page knows for sure that the hotspot
// really restarted. The version alone does not tell: its file changes before the reboot.
var runID = strconv.FormatInt(time.Now().UnixNano(), 36)

var restartReason atomic.Value // "", "update", "rollback", "reboot" or "setup"

func pendingRestart() string {
	s, _ := restartReason.Load().(string)
	return s
}

// announceRestart tells every open page that the hotspot is about to restart and gives
// them time to show the notice before the connection drops.
func announceRestart(reason string) {
	restartReason.Store(reason)
	broadcastEvent(map[string]any{"reason": reason, "run_id": runID})
	time.Sleep(restartNotice)
}

func broadcastEvent(v map[string]any) {
	b, _ := json.Marshal(v)
	sseMu.Lock()
	defer sseMu.Unlock()
	for cl := range sseClients {
		select {
		case cl.restart <- b:
		default:
		}
	}
}

var restartNotice = 3 * time.Second
