package main

import (
	"sync"
	"time"
)

// Progress of the public server lists, shown by the panel while they are downloaded.
type hostsSyncState struct {
	Running bool   `json:"running"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	OK      int    `json:"ok"`
	Failed  int    `json:"failed"`
	Ended   string `json:"ended,omitempty"`
}

var (
	hostsSyncMu   sync.Mutex
	hostsSync     hostsSyncState
	hostsSyncOKAt time.Time
)

func hostsSyncStatus() hostsSyncState {
	hostsSyncMu.Lock()
	defer hostsSyncMu.Unlock()
	return hostsSync
}

func setHostsSync(f func(*hostsSyncState)) {
	hostsSyncMu.Lock()
	f(&hostsSync)
	hostsSyncMu.Unlock()
}

// syncHostsOnce downloads every list unless another download is running or, when not
// forced, one has just finished (first boot asks from two places at the same time).
func syncHostsOnce(force bool) (started bool) {
	hostsSyncMu.Lock()
	if hostsSync.Running || (!force && !hostsSyncOKAt.IsZero() && time.Since(hostsSyncOKAt) < 10*time.Minute) {
		hostsSyncMu.Unlock()
		return false
	}
	hostsSync = hostsSyncState{Running: true, Total: len(upstreamHostSources)}
	hostsSyncMu.Unlock()
	go func() {
		ok, failed := refreshHostfiles()
		hostsSyncMu.Lock()
		hostsSync.Running, hostsSync.OK, hostsSync.Failed = false, ok, failed
		hostsSync.Done, hostsSync.Ended = hostsSync.Total, time.Now().UTC().Format(time.RFC3339)
		if ok > 0 {
			hostsSyncOKAt = time.Now()
		}
		hostsSyncMu.Unlock()
	}()
	return true
}

func syncHostsAndWait() {
	syncHostsOnce(false)
	for hostsSyncStatus().Running {
		time.Sleep(time.Second)
	}
}

// refreshAccessList rebuilds the DMR allow list when the RadioID list arrives after the
// owner typed the callsigns (typical on a brand-new card).
func refreshAccessList() {
	c := loadConfig()
	if accessMode(c) != "semi" {
		return
	}
	path := mmdvmDir + "/MMDVM-Host.ini"
	if readFile(path) == renderMMDVMHostINI(c) {
		return
	}
	if saveConfig(c) == nil {
		go reloadRadioWhenIdle()
	}
}
