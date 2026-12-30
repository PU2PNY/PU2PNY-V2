package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDirectRead(t *testing.T) {
	authEnv(t)
	chat = chatBox{}
	defer func() { chat = chatBox{}; direct.node = nil }()
	k, _ := newDirectKeys()
	n, err := newDirectNode(&direct, k, "PU2AAA", "", quick, false)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	direct.node = n
	read := func(from string, ids ...string) { b, _ := json.Marshal(ids); direct.Message(from, dkRead, b) }
	const id, f, late = "0123456789abcdef", "1123456789abcdef", "2123456789abcdef"
	chat.mu.Lock()
	chat.addLocked("PU2BBB", chatMessage{ID: id, From: "PU2AAA", Mine: true, State: map[string]string{"PU2BBB": "ok"}})
	chat.addLocked("PU2BBB", chatMessage{ID: f, From: "PU2AAA", Mine: true, State: map[string]string{"PU2BBB": "wait"}, File: &chatFile{}})
	chat.addLocked("PU2BBB", chatMessage{ID: late, From: "PU2AAA", Mine: true, State: map[string]string{"PU2BBB": "wait"}})
	chat.mu.Unlock()
	read("PU2ZZZ", id)
	if s := chatState("PU2BBB", id, "PU2BBB"); s != "ok" {
		t.Fatal("quem não recebeu disse que leu", s)
	}
	direct.Message("PU2BBB", dkRead, []byte("{"))
	read("PU2BBB", id, f, late)
	if chatState("PU2BBB", id, "PU2BBB") != "read" || chatState("PU2BBB", late, "PU2BBB") != "read" {
		t.Fatal("não marcou visualizada")
	}
	if chatState("PU2BBB", f, "PU2BBB") != "wait" || !chat.convs["PU2BBB"].Messages[1].seen["PU2BBB"] {
		t.Fatal("anexo ainda chegando não pode aparecer como visto")
	}
	direct.Message("PU2BBB", dkTextAck, []byte(id)) // late confirmation
	if chatState("PU2BBB", id, "PU2BBB") != "read" {
		t.Fatal("voltou para entregue")
	}
	// The other hotspot is away: the notice waits for the next time.
	chat.mu.Lock()
	chat.addLocked("PU2CCC", chatMessage{ID: id, From: "PU2CCC", Text: "oi"})
	chat.mu.Unlock()
	markChatRead(n, "PU2CCC")
	if chatUnread() != 0 {
		t.Fatal("continua não lida")
	}
	until(t, "tentar de novo depois", func() bool {
		chat.mu.Lock()
		defer chat.mu.Unlock()
		return !chat.convs["PU2CCC"].Messages[0].told
	})
}

type readHost struct {
	fakeHost
	got chan string
}

func (h *readHost) Message(from string, kind byte, body []byte) {
	if kind == dkRead {
		h.got <- from + string(body)
	}
}

// The notice crosses the real, encrypted path between two hotspots.
func TestDirectReadCrosses(t *testing.T) {
	authEnv(t)
	chat = chatBox{}
	defer func() { chat = chatBox{} }()
	srv := directServerForTest(t)
	ha := &readHost{fakeHost: fakeHost{proto: "DMR"}, got: make(chan string, 9)}
	k, _ := newDirectKeys()
	a, err := newDirectNode(ha, k, "PU2AAA", srv, quick, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	b := station(t, srv, "PU2BBB", &fakeHost{proto: "DMR", policy: "accept"})
	available(t, a, b)
	chat.mu.Lock()
	chat.addLocked("PU2AAA", chatMessage{ID: "0123456789abcdef", From: "PU2AAA", Text: "oi"})
	chat.mu.Unlock()
	markChatRead(b, "PU2AAA")
	select {
	case s := <-ha.got:
		if s != `PU2BBB["0123456789abcdef"]` {
			t.Fatal(s)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("o aviso não chegou")
	}
}
