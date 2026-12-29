package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The panel says "connected" only after the two radios are really ready.
func TestDirectOnlySaysConnectedWhenReady(t *testing.T) {
	srv := directServerForTest(t)
	hold := make(chan struct{})
	ha, hb := &slowHost{hold: hold}, &fakeHost{proto: "DMR", policy: "accept"}
	ha.proto = "DMR"
	a, b := stationOf(t, srv, "PU2AAA", ha), station(t, srv, "PU2BBB", hb)
	available(t, a, b)
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "o outro lado atender", func() bool { return strings.Contains(members(a), `"joining"`) })
	time.Sleep(3 * quick.ka)
	for _, n := range []*directNode{a, b} {
		if s := n.Snapshot()["state"]; s != "calling" {
			t.Fatal(n.name, "disse conectado sem o rádio pronto:", s, members(n))
		}
	}
	close(hold)
	until(t, "os dois prontos", func() bool { return a.Snapshot()["state"] == "active" && b.Snapshot()["state"] == "active" })
	if !ha.saw("live:PU2BBB") || !hb.saw("live:PU2AAA") {
		t.Fatal("faltou o aviso de conectado")
	}
	b.Hangup()
	until(t, "encerrar", func() bool { return ha.saw("ended:PU2BBB") || a.Snapshot()["state"] == "idle" })
	until(t, "apagar", func() bool { return ha.saw("erase:PU2BBB") && hb.saw("erase:PU2AAA") })
}

type slowHost struct {
	fakeHost
	hold chan struct{}
}

func (h *slowHost) TakeRadio(id, p string, out func([]byte)) error {
	<-h.hold
	return h.fakeHost.TakeRadio(id, p, out)
}

func stationOf(t *testing.T, srv, name string, h directHost) *directNode {
	t.Helper()
	k, _ := newDirectKeys()
	n, err := newDirectNode(h, k, name, srv, quick, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)
	return n
}

// fileHost receives files as the hotspot does.
type fileHost struct {
	fakeHost
	n *directNode
}

func (h *fileHost) Message(from string, kind byte, body []byte) {
	switch kind {
	case dkFile:
		onFileOffer(h.n, from, body)
	case dkFileData:
		onFileData(h.n, from, body)
	}
}

func TestDirectFile(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	chat = chatBox{}
	defer func() { chat = chatBox{}; direct.node = nil; files = map[string]*directFile{} }()
	srv := directServerForTest(t)
	old := filePace
	filePace = time.Millisecond
	defer func() { filePace = old }()
	ha, hb := &fakeHost{proto: "DMR"}, &fileHost{fakeHost: fakeHost{proto: "DMR", policy: "accept"}}
	a := station(t, srv, "PU2AAA", ha)
	b := stationOf(t, srv, "PU2BBB", hb)
	hb.n = b
	direct.node = a
	available(t, a, b)
	data := make([]byte, 300_123)
	_, _ = rand.Read(data)
	post := func(conv string) int {
		r := httptest.NewRequest("POST", "http://192.168.0.10/api/direct/file?c="+conv+"&name=..%2F..%2Ffoto%20do%20shack.jpg", bytes.NewReader(data))
		r.Header.Set("Origin", "http://192.168.0.10")
		r.Header.Set("Content-Type", "image/jpeg")
		w := httptest.NewRecorder()
		directFileHandler(w, r)
		return w.Code
	}
	if post("PU2BBB") != 409 {
		t.Fatal("anexo fora da chamada")
	}
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "ligar", func() bool { return a.Snapshot()["state"] == "active" && b.Snapshot()["state"] == "active" })
	var mu sync.Mutex
	i := 0
	a.mu.Lock()
	a.lose = func() bool { mu.Lock(); defer mu.Unlock(); i++; return i%6 == 0 }
	a.mu.Unlock()
	if x := post("PU2BBB"); x != 200 {
		t.Fatal(x)
	}
	got := func() *directFile {
		filesMu.Lock()
		defer filesMu.Unlock()
		for k, f := range files {
			if strings.HasPrefix(k, "PU2AAA/") && !f.mine && f.ready {
				return f
			}
		}
		return nil
	}
	until(t, "confirmação", func() bool {
		chat.mu.Lock()
		defer chat.mu.Unlock()
		for _, m := range chat.convs["PU2BBB"].Messages {
			if m.File != nil && m.State["PU2BBB"] == "ok" {
				return m.File.Name == "foto do shack.jpg"
			}
		}
		return false
	})
	_, m := c.do("GET", "/api/direct/chat?c=PU2BBB", "")
	if raw, _ := json.Marshal(m); !strings.Contains(string(raw), `"pct":100`) {
		t.Fatal(string(raw))
	}
	if f := got(); f == nil || !bytes.Equal(f.data, data) {
		t.Fatal("o arquivo chegou diferente")
	}
	erasePrivate("PU2BBB")
	erasePrivate("PU2AAA")
	if len(files) != 0 || chat.convs["PU2BBB"] != nil {
		t.Fatal("sobrou alguma coisa da conversa privada")
	}
}

// The pieces may come repeated, out of order and with a wrong sum.
func TestDirectFileReceive(t *testing.T) {
	_ = authEnv(t)
	chat = chatBox{}
	defer func() { chat = chatBox{}; files = map[string]*directFile{} }()
	h := &fakeHost{proto: "DMR"}
	n := station(t, "", "PU2AAA", h)
	n.mu.Lock()
	n.session = &directSession{ID: "x", Proto: "DMR", Members: map[string]*directMember{"PU2BBB": {Name: "PU2BBB", State: "ringing", live: true}}, Caller: true, Began: time.Now()}
	n.mu.Unlock()
	data := bytes.Repeat([]byte("73 de PU2BBB "), 200)
	offer := func(sid, sum string) string {
		id := newChatID()
		b, _ := json.Marshal(fileOffer{ID: id, SID: sid, Name: "a.html", Type: "text/html", Size: len(data), Sum: sum})
		onFileOffer(n, "PU2BBB", b)
		return id
	}
	sum := sha256Hex(data)
	offer("outra", sum)
	if len(files) != 0 {
		t.Fatal("arquivo de outra chamada")
	}
	id := offer("x", sum)
	f := files[fileKey("PU2BBB", id)]
	if f == nil || f.offer.Type != "application/octet-stream" {
		t.Fatal("oferta", f)
	}
	bid := []byte(mustHex(id))
	for _, i := range []int{2, 0, 0, 1} {
		p := append(append([]byte(nil), bid...), 0, 0, 0, byte(i), 0)
		onFileData(n, "PU2BBB", append(p, data[i*fileChunk:minInt((i+1)*fileChunk, len(data))]...))
		onFileData(n, "PU2ZZZ", append(p, data[:fileChunk]...))
	}
	until(t, "ficar pronto", func() bool { filesMu.Lock(); defer filesMu.Unlock(); return f.ready })
	w := httptest.NewRecorder()
	directFileHandler(w, httptest.NewRequest(http.MethodGet, "/api/direct/file?from=PU2BBB&id="+id, nil))
	if !bytes.Equal(w.Body.Bytes(), data) || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal(w.Code, w.Header())
	}
}

func TestPrivateChatNeverOnCard(t *testing.T) {
	_ = authEnv(t)
	chat = chatBox{}
	defer func() { chat = chatBox{} }()
	chat.mu.Lock()
	chat.addLocked("PU2BBB", chatMessage{ID: "1", From: "PU2BBB", Text: "segredo"})
	chat.addLocked("PU2CCC", chatMessage{ID: "2", From: "PU2CCC", Text: "comum"})
	chat.mu.Unlock()
	chat.keepPrivate("PU2BBB")
	chat.save()
	if s := readFile(setupStatePath("direct-chat.json")); strings.Contains(s, "segredo") || !strings.Contains(s, "comum") {
		t.Fatal(s)
	}
}

// The D-Star state is not forgotten after a long conversation fills the log.
func TestDstarLinkSurvivesLongLog(t *testing.T) {
	old := dstarLogP
	dstarLogP = t.TempDir() + "/d.log"
	defer func() { dstarLogP = old; resetGatewayLinks() }()
	resetGatewayLinks()
	f, _ := os.Create(dstarLogP)
	defer f.Close()
	_, _ = f.WriteString("DCS link to XLX026 E established\n")
	_, _ = f.WriteString(strings.Repeat("header from PU2PNY to CQCQCQ\n", 8000))
	if l, name := dstarLink(); l.State != linkConnected || l.Module != "E" || name != "XLX026" {
		t.Fatal(l, name)
	}
	_, _ = f.WriteString("DCS link to XLX026 E has failed (poll inactivity)\n")
	if l, _ := dstarLink(); l.State != linkDisconnected {
		t.Fatal(l)
	}
}

func TestLinkIsHonest(t *testing.T) {
	_ = authEnv(t)
	resetGatewayLinks()
	defer resetGatewayLinks()
	c := Config{Protocol: "YSF", NetworkKind: "YSF", ServerName: "BR-XLX026"}
	recordGatewayMQTT("ysf-gateway/json", []byte(`{"link":{"action":"linking","reason":"established","reflector":"BR-XLX026"}}`))
	if l, _ := gatewayLinkFor(c); l.State != linkConnected {
		t.Fatal(l)
	}
	staleGatewayLinks()
	if l, _ := gatewayLinkFor(c); l.State != linkConnecting {
		t.Fatal("continuou conectado depois de muito tempo sem internet", l)
	}
	directHeld.Store(true)
	defer directHeld.Store(false)
	if directLive() {
		t.Fatal(errors.New("ligado sem chamada"))
	}
}

func sha256Hex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func mustHex(s string) string   { b, _ := hex.DecodeString(s); return string(b) }

func TestDirectBusyStatus(t *testing.T) {
	srv := directServerForTest(t)
	ha, hb, hc := &fakeHost{proto: "DMR"}, &fakeHost{proto: "DMR", policy: "accept"}, &fakeHost{proto: "DMR"}
	a, b, c := station(t, srv, "PU2AAA", ha), station(t, srv, "PU2BBB", hb), station(t, srv, "PU2CCC", hc)
	available(t, a, b, c)
	if on, busy := c.status("PU2BBB"); !on || busy {
		t.Fatal("livre", on, busy)
	}
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "ligar", func() bool { return b.Snapshot()["state"] == "active" })
	if on, busy := c.status("PU2BBB"); !on || !busy {
		t.Fatal("ocupado", on, busy)
	}
	b.Close()
	if on, _ := c.status("PU2BBB"); on {
		t.Fatal("desligado")
	}
}
