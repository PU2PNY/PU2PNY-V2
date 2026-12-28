package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeHost struct {
	mu     sync.Mutex
	proto  string
	modes  []string
	policy string
	known  map[string][2]string
	fail   error
	out    func([]byte)
	radio  int
	got    [][]byte
	events []string
}

func (h *fakeHost) set(proto, policy string) {
	h.mu.Lock()
	h.proto, h.policy = proto, policy
	h.mu.Unlock()
}
func (h *fakeHost) Proto() string { h.mu.Lock(); defer h.mu.Unlock(); return h.proto }
func (h *fakeHost) CanUse(p string) bool {
	return p == h.Proto() || strings.Contains(strings.Join(h.modes, " "), p)
}
func (h *fakeHost) Policy(string, directInvite) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.policy
}
func (h *fakeHost) KnownKeys(n string) (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.known[n][0], h.known[n][1]
}
func (h *fakeHost) TakeRadio(_, _ string, out func([]byte)) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fail != nil {
		return h.fail
	}
	h.out = out
	h.radio++
	return nil
}
func (h *fakeHost) Deliver(_ string, f []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.got = append(h.got, append([]byte(nil), f...))
}
func (h *fakeHost) ReleaseRadio(string) { h.mu.Lock(); h.radio--; h.mu.Unlock() }
func (h *fakeHost) Changed(e, w string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, e+":"+w)
}
func (h *fakeHost) Message(from string, kind byte, body []byte) {
	h.Changed("text"+string(kind), from+"="+string(body))
}
func (h *fakeHost) count() int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.got) }
func (h *fakeHost) on() int    { h.mu.Lock(); defer h.mu.Unlock(); return h.radio }
func (h *fakeHost) saw(e string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Contains(" "+strings.Join(h.events, " ")+" ", " "+e+" ")
}

var quick = directTimes{register: 700 * time.Millisecond, punch: 500 * time.Millisecond, relay: 600 * time.Millisecond,
	ring: 2 * time.Second, ka: 200 * time.Millisecond, lost: 1200 * time.Millisecond, tick: 50 * time.Millisecond, link: 500 * time.Millisecond, search: 2 * time.Second}

// directServerForTest runs the very program that is on the real server.
func directServerForTest(t *testing.T) string {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	l, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	addr := l.LocalAddr().String()
	l.Close()
	cmd := exec.Command(py, "../../../server/2pny-direct-server-0.3.24.py", "--host", "127.0.0.1", "--port", addr[strings.LastIndex(addr, ":")+1:])
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return addr
}

func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(12 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("não aconteceu: %s", what)
}

func station(t *testing.T, srv, name string, h *fakeHost, relayOnly ...bool) *directNode {
	t.Helper()
	k, err := newDirectKeys()
	if err != nil {
		t.Fatal(err)
	}
	n, err := newDirectNode(h, k, name, srv, quick, len(relayOnly) > 0 && relayOnly[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Close)
	return n
}

func available(t *testing.T, ns ...*directNode) {
	t.Helper()
	for _, n := range ns {
		until(t, "registro", func() bool { return n.Snapshot()["available"] == true })
	}
}

func members(n *directNode) string {
	b, _ := json.Marshal(n.Snapshot()["members"])
	return string(b)
}

func dmrFrame(n byte, end bool) []byte {
	f := make([]byte, 55)
	copy(f, "DMRD")
	f[4] = n
	f[20] = n
	if end {
		f[15] = 0x22
	}
	return f
}

func TestDirectCallBothWays(t *testing.T) {
	for _, relayOnly := range []bool{false, true} {
		srv := directServerForTest(t)
		ha, hb := &fakeHost{proto: "DMR", policy: "ask"}, &fakeHost{proto: "DMR", policy: "ask"}
		a, b := station(t, srv, "PU2AAA", ha, relayOnly), station(t, srv, "PU2BBB", hb, relayOnly)
		available(t, a, b)
		if err := a.Call([]string{"pu2bbb"}, ""); err != nil {
			t.Fatal(err)
		}
		until(t, "tocar", func() bool { return b.Snapshot()["state"] == "incoming" })
		if ha.on() != 0 || hb.on() != 0 {
			t.Fatal("o rádio saiu do servidor antes de alguém atender")
		}
		if err := b.Answer(true); err != nil {
			t.Fatal(err)
		}
		until(t, "ligar", func() bool { return ha.on() == 1 && hb.on() == 1 && a.Snapshot()["state"] == "active" })
		want := map[bool]string{true: `"path":"server"`, false: `"path":"direct"`}[relayOnly]
		if !strings.Contains(members(a), want) || !strings.Contains(members(b), want) {
			t.Fatalf("caminho errado: %s / %s", members(a), members(b))
		}
		for i := 0; i < 50; i++ {
			ha.out(dmrFrame(byte(i), i == 49))
			time.Sleep(time.Millisecond)
		}
		until(t, "50 quadros", func() bool { return hb.count() == 50 })
		hb.mu.Lock()
		for i, f := range hb.got {
			if !bytes.Equal(f, dmrFrame(byte(i), i == 49)) {
				t.Fatalf("quadro %d mudou no caminho", i)
			}
		}
		hb.mu.Unlock()
		hb.out(dmrFrame(7, false))
		until(t, "voz de volta", func() bool { return ha.count() == 1 })
		time.Sleep(3 * quick.lost / 2) // a silent call stays up
		if a.Snapshot()["state"] != "active" {
			t.Fatal("a chamada caiu em silêncio")
		}
		b.Hangup()
		until(t, "desligar", func() bool { return ha.on() == 0 && hb.on() == 0 && a.Snapshot()["state"] == "idle" })
		if !strings.Contains(a.Snapshot()["last"].(string), "saiu") {
			t.Fatal(a.Snapshot()["last"])
		}
	}
}

func TestDirectRefusals(t *testing.T) {
	srv := directServerForTest(t)
	ha, hb := &fakeHost{proto: "DSTAR"}, &fakeHost{proto: "DSTAR", policy: "ask"}
	a, b := station(t, srv, "PU2AAA", ha), station(t, srv, "PU2BBB", hb)
	available(t, a, b)
	last := func(x string) func() bool {
		return func() bool {
			return a.Snapshot()["state"] == "idle" && strings.Contains(a.Snapshot()["last"].(string), x)
		}
	}
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "tocar", func() bool { return b.Snapshot()["state"] == "incoming" })
	_ = b.Answer(false)
	until(t, "recusa", last("recusou"))
	_ = a.Call([]string{"PU2ZZZ"}, "")
	until(t, "fora do ar", last("não está disponível"))
	_ = a.Call([]string{"PU2BBB"}, "") // nobody answers
	until(t, "não atendeu", last("não atendeu"))
	until(t, "chamada perdida", func() bool { return hb.saw("missed:PU2AAA") })
	hb.set("DSTAR", "refuse") // blocked: it does not even ring
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "bloqueado", last("recusou"))
	hb.set("YSF", "ask")
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "sem o modo", last("não tem este modo"))
	ha.set("P25", "")
	if a.Call([]string{"PU2BBB"}, "") == nil {
		t.Fatal("P25 não é aceito")
	}
	ha.set("DSTAR", "")
	if a.Call([]string{"PU2AAA"}, "") == nil || a.Call(strings.Fields("PU2B PU2C PU2D PU2E PU2F"), "") == nil {
		t.Fatal("ligar para si mesmo, ou para gente demais")
	}
	if ha.on() != 0 || hb.on() != 0 {
		t.Fatal("o rádio não voltou")
	}
}

func TestDirectGroup(t *testing.T) {
	srv := directServerForTest(t)
	h := []*fakeHost{{proto: "YSF"}, {proto: "YSF", policy: "accept"}, {proto: "YSF", policy: "accept"}}
	a, b, c := station(t, srv, "PU2AAA", h[0]), station(t, srv, "PU2BBB", h[1]), station(t, srv, "PU2CCC", h[2])
	available(t, a, b, c)
	if err := a.Call([]string{"PU2BBB", "PU2CCC", "PU2OFF"}, "Clube"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []*directNode{a, b, c} {
		t.Cleanup(func() { t.Log(n.name, members(n), n.last) })
		until(t, "grupo todo ligado", func() bool { return strings.Count(members(n), `"connected"`) == 2 })
	}
	frame := make([]byte, 155)
	copy(frame, "YSFD")
	h[1].out(frame) // B talks: A and C listen, although A made the call
	until(t, "todos ouvem", func() bool { return h[0].count() == 1 && h[2].count() == 1 })
	h[2].out(frame) // C over B: B is still talking for A
	time.Sleep(200 * time.Millisecond)
	if h[0].count() != 1 {
		t.Fatal("duas vozes ao mesmo tempo")
	}
	a.Hangup() // whoever called leaves; the others go on
	until(t, "A saiu", func() bool { return h[0].on() == 0 && strings.Contains(members(b), `"left"`) })
	time.Sleep(directFloor)
	h[1].out(frame)
	until(t, "B e C continuam", func() bool { return h[2].count() == 2 })
}

func TestDirectLosesPeerAndRadioFailure(t *testing.T) {
	srv := directServerForTest(t)
	ha, hb := &fakeHost{proto: "DMR"}, &fakeHost{proto: "DMR", policy: "accept"}
	a, b := station(t, srv, "PU2AAA", ha), station(t, srv, "PU2BBB", hb)
	available(t, a, b)
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "ligar", func() bool { return ha.on() == 1 && hb.on() == 1 })
	b.conn.Close() // power cut on the other side
	until(t, "perceber a queda", func() bool { return ha.on() == 0 && a.Snapshot()["state"] == "idle" })
	b.Close()

	hc := &fakeHost{proto: "DMR", policy: "accept", fail: errors.New("sem rádio")}
	c := station(t, srv, "PU2CCC", hc)
	available(t, c)
	_ = a.Call([]string{"PU2CCC"}, "")
	until(t, "avisar quem chamou", func() bool { return a.Snapshot()["state"] == "idle" })
	if ha.on() != 0 {
		t.Fatal("rádio preso")
	}
}

func TestDirectIdentity(t *testing.T) {
	srv := directServerForTest(t)
	ha, hb := &fakeHost{proto: "DMR"}, &fakeHost{proto: "DMR", policy: "accept"}
	a, b := station(t, srv, "PU2AAA", ha), station(t, srv, "PU2BBB", hb)
	available(t, a, b)
	// Somebody else using the callsign of a saved contact is not called.
	other, _ := newDirectKeys()
	ha.mu.Lock()
	ha.known = map[string][2]string{"PU2BBB": {other.edPub(), other.xPub()}}
	ha.mu.Unlock()
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "identidade diferente", func() bool { return strings.Contains(a.Snapshot()["last"].(string), "identidade") })
	if hb.on() != 0 {
		t.Fatal("ligou para o impostor")
	}
	// Second hotspot of the same operator.
	h2 := &fakeHost{proto: "DMR"}
	n2 := station(t, srv, "PU2BBB", h2)
	hc := &fakeHost{proto: "DMR", policy: "ask"}
	c := station(t, srv, "PU2CCC", hc)
	n2.friends(map[string]string{"PU2CCC": c.keys.xPub()}) // a contact loaded before the name is settled
	until(t, "segundo hotspot", func() bool { s := n2.Snapshot(); return s["available"] == true && s["name"] == "PU2BBB-1" })
	if err := n2.Call([]string{"PU2CCC"}, ""); err != nil {
		t.Fatal(err)
	}
	until(t, "contato antigo recebe a chamada do nome novo", func() bool { return hc.saw("incoming:PU2BBB-1") })
}

func TestDirectPacketSecurity(t *testing.T) {
	ka, _ := newDirectKeys()
	kb, _ := newDirectKeys()
	shared, _ := ka.X.ECDH(kb.X.PublicKey())
	h := directHeader{kind: dkVoice, epoch: [8]byte{1}, seq: 9, from: "PU2AAA", to: "PU2BBB"}
	c, _ := directCipher(shared, h.from, h.to, h.epoch)
	p := directSeal(c, h, []byte("voz"))
	got, err := directParse(p)
	if err != nil || got.seq != 9 || got.from != "PU2AAA" {
		t.Fatal(got, err)
	}
	for i := range p {
		q := append([]byte(nil), p...)
		q[i] ^= 1
		if g, err := directParse(q); err == nil {
			if _, err = c.Open(nil, directNonce(g.seq), q[g.size:], q[:g.size]); err == nil {
				t.Fatalf("aceitou o byte %d alterado", i)
			}
		}
	}
	for i := 0; i < len(p); i++ {
		_, _ = directParse(p[:i]) // must not panic
	}
	var w replayWindow
	for _, x := range []struct {
		seq uint64
		ok  bool
	}{{5, true}, {5, false}, {7, true}, {6, true}, {6, false}, {200, true}, {100, false}, {199, true}} {
		if w.accept(x.seq) != x.ok {
			t.Fatal("repetição", x)
		}
	}
}

func TestDirectAdapt(t *testing.T) {
	c := Config{Callsign: "PU2PNY", DStarLocalMod: "C", RXHz: 1, TXHz: 1}
	if directAdapt("DMR", dmrFrame(1, false), c)[15]&0x80 == 0 {
		t.Fatal("simplex só aceita o slot 2")
	}
	f := make([]byte, 49)
	copy(f, "DSRP")
	f[4] = 0x20
	copy(f[8+27:], "PY2XYZ  ")
	out := directAdapt("DSTAR", f, c)
	if string(out[11:19]) != "PU2PNY C" || string(out[19:27]) != "PU2PNY G" || string(out[27:35]) != "CQCQCQ  " || string(out[35:43]) != "PY2XYZ  " {
		t.Fatalf("%q", out)
	}
	if crc := dstarHeaderCRC(out[8:47]); out[47] != byte(crc) || out[48] != byte(crc>>8) {
		t.Fatal("crc")
	}
}

func TestDirectCommandsByRadio(t *testing.T) {
	for _, x := range []struct {
		mode, dst, dg string
		group         bool
		want          rfCommand
	}{
		{"DSTAR", "DIR3", "", false, rfCommand{Contact: 3}}, {"DSTAR", "SIM", "", false, rfCommand{Direct: "answer"}},
		{"DMR", "9021", "", false, rfCommand{Contact: 1}}, {"DMR", "9000", "", false, rfCommand{Direct: "hangup"}},
		{"YSF", "", "79", true, rfCommand{Contact: 9}}, {"YSF", "", "80", true, rfCommand{Direct: "answer"}},
	} {
		if got, ok := parseDirectCommand(x.mode, x.dst, x.dg, x.group); !ok || got != x.want {
			t.Fatal(x, got)
		}
		if _, ok := parseRFCommand(x.mode, x.dst, x.dg, x.group); ok {
			t.Fatal("já era um comando da R21", x)
		}
	}
	for _, x := range [][3]string{{"DSTAR", "DIR0", ""}, {"DSTAR", "CQCQCQ", ""}, {"DMR", "9020", ""}, {"YSF", "", "70"}, {"YSF", "", "00"}, {"P25", "9021", ""}} {
		if _, ok := parseDirectCommand(x[0], x[1], x[2], false); ok {
			t.Fatal("não é comando", x)
		}
	}
	if _, ok := parseDirectCommand("DMR", "9021", "", true); ok {
		t.Fatal("TG 9021 não é comando")
	}
}

// fakeDHT answers like the nodes of the public network (BEP 5), without any PU2PNY code.
func fakeDHT(t *testing.T, count int) string {
	t.Helper()
	var all []dhtNode
	var conns []*net.UDPConn
	for i := 0; i < count; i++ {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		n := dhtNode{addr: c.LocalAddr().(*net.UDPAddr)}
		_, _ = rand.Read(n.id[:])
		all, conns = append(all, n), append(conns, c)
		t.Cleanup(func() { c.Close() })
	}
	compact := func(a *net.UDPAddr) string {
		return string(a.IP.To4()) + string([]byte{byte(a.Port >> 8), byte(a.Port)})
	}
	for i := range conns {
		go func(me dhtNode, c *net.UDPConn) {
			held := map[string]map[string]bool{}
			buf := make([]byte, 2000)
			for {
				k, from, err := c.ReadFromUDP(buf)
				if err != nil {
					return
				}
				v, _, ok := bdecode(buf[:k], 0)
				m, _ := v.(map[string]any)
				a, _ := m["a"].(map[string]any)
				h, _ := a["info_hash"].(string)
				if !ok || len(h) != 20 {
					continue
				}
				tid := m["t"].(string)
				if m["q"] == "announce_peer" {
					if a["token"] == "tk"+from.String() && a["implied_port"] == int64(1) {
						if held[h] == nil {
							held[h] = map[string]bool{}
						}
						held[h][compact(from)] = true
					}
					continue
				}
				var hh [20]byte
				copy(hh[:], h)
				near := append([]dhtNode(nil), all...)
				sort.Slice(near, func(i, j int) bool { return closer(hh, near[i].id, near[j].id) })
				nodes, values := "", ""
				for _, x := range near[:8] {
					nodes += string(x.id[:]) + compact(x.addr)
				}
				for x := range held[h] {
					values += bstr(x)
				}
				if values != "" {
					values = "6:valuesl" + values + "e"
				}
				_, _ = c.WriteToUDP([]byte("d1:rd2:id"+bstr(string(me.id[:]))+"5:nodes"+bstr(nodes)+"5:token"+bstr("tk"+from.String())+values+"e1:t"+bstr(tid)+"1:y1:re"), from)
			}
		}(all[i], conns[i])
	}
	return all[0].addr.String()
}

func TestDirectWithoutServer(t *testing.T) {
	old := dhtBootstrap
	dhtBootstrap = []string{fakeDHT(t, 40)}
	defer func() { dhtBootstrap = old }()
	h := []*fakeHost{{proto: "DMR"}, {proto: "DMR", policy: "accept"}, {proto: "DMR", policy: "accept"}}
	a, b, c := station(t, "", "PU2AAA", h[0]), station(t, "", "PU2BBB", h[1]), station(t, "", "PU2CCC", h[2])
	pair := func(x, y *directNode, hx, hy *fakeHost) { // both paste the code of the other
		for _, z := range []struct {
			n *directNode
			c string
		}{{x, directCode(y.name, y.keys)}, {y, directCode(x.name, x.keys)}} {
			who, key, err := parseDirectCode(z.c)
			if err != nil {
				t.Fatal(err)
			}
			z.n.friends(map[string]string{who: key})
			_ = z.n
		}
	}
	pair(a, b, h[0], h[1])
	until(t, "A e B se acharem", func() bool { return a.linked("PU2BBB") != nil && b.linked("PU2AAA") != nil })
	_, ka, _ := parseDirectCode(directCode(a.name, a.keys))
	_, kb, _ := parseDirectCode(directCode(b.name, b.keys))
	_, kc, _ := parseDirectCode(directCode(c.name, c.keys))
	a.friends(map[string]string{"PU2BBB": kb, "PU2CCC": kc})
	c.friends(map[string]string{"PU2AAA": ka})
	until(t, "A e C se acharem", func() bool { return a.linked("PU2CCC") != nil })
	a.send(a.linked("PU2BBB"), dkText, []byte("oi"))
	until(t, "texto", func() bool { return h[1].saw("textM:PU2AAA=oi") })
	// B and C never exchanged codes: A introduces them in the call.
	if err := a.Call([]string{"PU2BBB", "PU2CCC"}, "Clube"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []*directNode{a, b, c} {
		until(t, "grupo sem servidor", func() bool { return strings.Count(members(n), `"direct"`) == 2 })
	}
	h[1].out(dmrFrame(5, false))
	until(t, "todos ouvem", func() bool { return h[0].count() == 1 && h[2].count() == 1 })
}

func TestDirectCode(t *testing.T) {
	k, _ := newDirectKeys()
	code := directCode("PU2AAA-1", k)
	if n, x, err := parseDirectCode(" " + code[:20] + "\n" + code[20:]); err != nil || n != "PU2AAA-1" || x != k.xPub() {
		t.Fatal(n, x, err)
	}
	for i := range code {
		b := []byte(code)
		if b[i]++; b[i] == '.' {
			b[i]++
		}
		if _, _, err := parseDirectCode(string(b)); err == nil {
			t.Fatal("aceitou código com erro na posição", i)
		}
	}
	for _, x := range []string{"", "..", "d", "d1:", "l", "i", "99999:x", strings.Repeat("l", 5000)} {
		bdecode([]byte(x), 0) // must not panic
	}
}

func TestDirectChat(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	chat = chatBox{}
	defer func() { chat = chatBox{}; direct.node = nil }()
	k, _ := newDirectKeys()
	n, err := newDirectNode(&direct, k, "PU2AAA", "", quick, false)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	direct.node = n
	conv := func(id string) string { b, _ := json.Marshal(chatSnapshot(id)); return string(b) }
	text := func(from, group, id, s string) {
		b, _ := json.Marshal(chatWire{ID: id, Group: group, Text: s, TS: time.Now().Unix()})
		direct.Message(from, dkText, b)
	}
	text("PU2BBB", "", "0123456789abcdef", "olá <b>\u202Emundo")
	text("PU2BBB", "", "0123456789abcdef", "olá de novo") // repeated by the network
	if s := conv("PU2BBB"); strings.Count(s, `"id":"0123456789abcdef"`) != 1 || strings.Contains(s, "\u202E") || chatUnread() != 1 {
		t.Fatal(s)
	}
	if code, _ := c.do("POST", "/api/direct/action", `{"action":"send","id":"PU2BBB","text":"tudo bem?"}`); code != 200 {
		t.Fatal(code)
	}
	if code, _ := c.do("POST", "/api/direct/action", `{"action":"send","id":"PU2BBB","text":"`+strings.Repeat("a", chatMaxText+1)+`"}`); code != 409 {
		t.Fatal("mensagem grande demais", code)
	}
	var id string
	for _, m := range chat.convs["PU2BBB"].Messages {
		if m.Mine {
			id = m.ID
		}
	}
	direct.Message("PU2ZZZ", dkTextAck, []byte(id)) // not who received it
	if chatState("PU2BBB", id, "PU2BBB") != "wait" {
		t.Fatal("confirmação de outra pessoa")
	}
	direct.Message("PU2BBB", dkTextAck, []byte(id))
	if chatState("PU2BBB", id, "PU2BBB") != "ok" {
		t.Fatal("não confirmou")
	}
	// Groups: only from contacts, changed only by the owner.
	g := directGroup{ID: "aaaaaaaaaaaaaaaa", Name: "Clube", Owner: "PU2BBB", Members: []string{"PU2BBB", "PU2AAA", "PU2CCC"}}
	send := func(from string, g directGroup) { b, _ := json.Marshal(g); direct.Message(from, dkGroup, b) }
	send("PU2BBB", g)
	if len(loadDirectStore().Groups) != 0 {
		t.Fatal("grupo de estranho")
	}
	c.do("POST", "/api/direct/action", `{"action":"add","callsign":"PU2BBB"}`)
	send("PU2BBB", g)
	g.Name = "Invadido"
	send("PU2CCC", g)
	if l := loadDirectStore().Groups; len(l) != 1 || l[0].Name != "Clube" {
		t.Fatal(l)
	}
	text("PU2CCC", g.ID, "1123456789abcdef", "no grupo")
	text("PU2DDD", g.ID, "2123456789abcdef", "intruso")
	if s := conv("#" + g.ID); !strings.Contains(s, "no grupo") || strings.Contains(s, "intruso") {
		t.Fatal(s)
	}
	c.do("POST", "/api/direct/action", `{"action":"block","callsign":"PU2BBB"}`)
	text("PU2BBB", "", "3123456789abcdef", "bloqueado")
	for i := 0; i < 50; i++ {
		text("PU2EEE", "", fmt.Sprintf("4%015d", i), "spam")
	}
	if strings.Contains(conv("PU2BBB"), "bloqueado") || len(chat.convs["PU2EEE"].Messages) != 30 {
		t.Fatal("bloqueio ou limite", len(chat.convs["PU2EEE"].Messages))
	}
	c.do("POST", "/api/direct/action", `{"action":"only","on":true}`)
	text("PU2FFF", "", "5123456789abcdef", "estranho")
	if chat.convs["PU2FFF"] != nil || direct.Policy("PU2FFF", directInvite{}) != "refuse" {
		t.Fatal("só contatos")
	}
	chat.save()
	chat = chatBox{}
	if !strings.Contains(conv("PU2BBB"), "tudo bem?") {
		t.Fatal("não ficou guardado")
	}
}

func TestDirectAPI(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	k0, _ := newDirectKeys()
	n0, err := newDirectNode(&direct, k0, "PU2AAA", "", quick, false)
	if err != nil {
		t.Fatal(err)
	}
	defer n0.Close()
	post := func(body string) (int, string) {
		w, b := c.do("POST", "/api/direct/action", body)
		return w, marshalCompact(b)
	}
	if code, _ := post(`{"action":"call","callsign":"PU2XYZ"}`); code != 409 {
		t.Fatal("chamada com a função desligada", code)
	}
	direct.node = n0
	defer func() { direct.node = nil }()
	for _, x := range []struct {
		body string
		code int
	}{
		{`{"action":"add","callsign":"py2abc","name":"Zé"}`, 200}, {`{"action":"add","callsign":"../x"}`, 400},
		{`{"action":"group-save","name":"Clube","members":["PY2ABC","PU2XYZ"]}`, 200},
		{`{"action":"group-save","name":"Clube","members":["A!"]}`, 400}, {`{"action":"block","callsign":"PU2BAD"}`, 200},
		{`{"action":"group-save","name":"X","members":["PY2A","PY2B","PY2C","PY2D","PY2E"]}`, 400},
		{`{"action":"auto","on":true}`, 200}, {`{"action":"nada"}`, 400},
	} {
		if code, b := post(x.body); code != x.code {
			t.Fatal(x.body, code, b)
		}
	}
	_ = editDirectStore(func(d *directStore) error { d.Contacts[0].X = "chave"; return nil })
	if direct.Policy("PU2BAD", directInvite{}) != "refuse" || direct.Policy("PY2ABC", directInvite{}) != "accept" || direct.Policy("PU2XYZ", directInvite{}) != "ask" {
		t.Fatal("política")
	}
	_, m := c.do("GET", "/api/direct", "")
	b := marshalCompact(m)
	if !strings.Contains(b, `"PY2ABC"`) || !strings.Contains(b, `"Clube"`) || strings.Contains(b, "chave") {
		t.Fatal(b)
	}
	if _, _, err := loadDirectKeys(); err != nil {
		t.Fatal(err)
	}
	if _, fresh, _ := loadDirectKeys(); fresh {
		t.Fatal("a identidade tem que ser a mesma depois de reiniciar")
	}
	if strings.Contains(buildReport(), "x25519_private") {
		t.Fatal("chave no relatório")
	}
}

func TestDirectRepairsLoss(t *testing.T) {
	srv := directServerForTest(t)
	ha, hb := &fakeHost{proto: "DMR"}, &fakeHost{proto: "DMR", policy: "accept"}
	a, b := station(t, srv, "PU2AAA", ha), station(t, srv, "PU2BBB", hb)
	available(t, a, b)
	_ = a.Call([]string{"PU2BBB"}, "")
	until(t, "ligar", func() bool { return ha.on() == 1 && hb.on() == 1 })
	var mu sync.Mutex
	i := 0
	a.mu.Lock()
	a.lose = func() bool { mu.Lock(); defer mu.Unlock(); i++; return i%5 == 0 } // 20% lost
	a.mu.Unlock()
	for k := 0; k < 60; k++ {
		ha.out(dmrFrame(byte(k), false))
		time.Sleep(20 * time.Millisecond)
	}
	until(t, "todos os quadros", func() bool { return hb.count() == 60 })
	for k, f := range hb.got {
		if f[4] != byte(k) {
			t.Fatal("fora de ordem", k)
		}
	}
	// The direct path dies in the middle: the call goes on through the server.
	a.mu.Lock()
	a.lose = nil
	a.peers["PU2BBB"].addr = &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}
	a.mu.Unlock()
	b.mu.Lock()
	b.peers["PU2AAA"].addr = &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}
	b.mu.Unlock()
	until(t, "trocar de caminho", func() bool {
		return strings.Contains(members(a), `"server"`) && strings.Contains(members(b), `"server"`)
	})
	ha.out(dmrFrame(99, false))
	until(t, "voz pelo servidor", func() bool { return hb.count() == 61 })
}

func TestDirectRadioOffKeepsItOff(t *testing.T) {
	c := authEnv(t)("192.168.0.10")
	starts := 0
	old := rfCmdApply
	rfCmdApply = func() { starts++ }
	defer func() { rfCmdApply = old; directHeld.Store(false); direct.node = nil }()
	k, _ := newDirectKeys()
	n, err := newDirectNode(&direct, k, "PU2AAA", "", quick, false)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	direct.node, direct.owner, direct.before = n, "x", &ProtocolProfile{Protocol: "DSTAR", RXHz: 433500000}
	directHeld.Store(true)
	n.mu.Lock()
	n.session = &directSession{ID: "x", Proto: "DMR", Joined: true, Caller: true, Began: time.Now(), Members: map[string]*directMember{"PU2BBB": {Name: "PU2BBB", State: "ringing"}}}
	n.mu.Unlock()
	c.do("POST", "/api/system", `{"action":"operational-off"}`)
	if n.Snapshot()["state"] != "idle" || directHeld.Load() || starts != 0 {
		t.Fatal("a chamada continuou, ou religou o rádio", starts)
	}
}
