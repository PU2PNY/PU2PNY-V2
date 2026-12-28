package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestR19AddressNames(t *testing.T) {
	if mdnsHosts[0] != "pu2pny-v2.local" || mdnsHosts[1] != "pu2pny.local" {
		t.Fatalf("nomes: %v", mdnsHosts)
	}
}

func TestR19UpdateCheckWhenInternetArrives(t *testing.T) {
	if defaultIface() == "" {
		t.Skip("sem rota padrão neste ambiente")
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "ainda não", 503)
			return
		}
		_, _ = w.Write([]byte(`{"schema":1,"version":"nova-r19","package":"http://x/p","sha256":"` + strings.Repeat("a", 64) + `"}`))
	}))
	defer srv.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	probe := ln.Addr().String()
	ln.Close() // sem internet no começo
	otaManifestURL, netProbeAddrs = srv.URL, probe
	updateWatchOffline, updateWatchOnline, updateWatchRetry = 200*time.Millisecond, time.Hour, 100*time.Millisecond
	cl := &sseClient{restart: make(chan []byte, 4)}
	sseMu.Lock()
	sseClients[cl] = struct{}{}
	sseMu.Unlock()
	defer func() { sseMu.Lock(); delete(sseClients, cl); sseMu.Unlock() }()
	netUpMu.Lock()
	netUpAt = time.Time{}
	netUpMu.Unlock()
	go startUpdateWatch()
	time.Sleep(time.Second)
	if hits.Load() != 0 {
		t.Fatal("procurou sem internet")
	}
	if ln, err = net.Listen("tcp", probe); err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	select {
	case b := <-cl.restart:
		if !strings.Contains(string(b), `"update"`) || hits.Load() != 2 {
			t.Fatalf("%s hits=%d", b, hits.Load())
		}
	case <-time.After(12 * time.Second):
		t.Fatal("não avisou")
	}
}
