package main

import (
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Direct calls, part 2: finding the other hotspots, inviting them, and the conversation.
// Every participant is connected to every other one; nobody is the center.

const directPort = 43071

const directMaxPeople = 5 // with this hotspot

var directNameRx = regexp.MustCompile(`^[A-Z0-9]{3,8}(-[0-9]{1,2})?$`)

type directTimes struct {
	register, punch, relay, ring, ka, lost, tick time.Duration
	link, search                                 time.Duration // serverless: keep a path open, look for who is missing
}

var directDefaults = directTimes{register: 20 * time.Second, punch: 2500 * time.Millisecond, relay: 4 * time.Second,
	ring: 40 * time.Second, ka: 4 * time.Second, lost: 15 * time.Second, tick: time.Second, link: 20 * time.Second, search: time.Minute}

type directPeer struct {
	name     string
	ed, x    string
	shared   []byte
	tx       cipher.AEAD
	rx       map[[8]byte]cipher.AEAD
	win      map[[8]byte]*replayWindow
	addr     *net.UDPAddr   // where it answers directly
	try      []*net.UDPAddr // where it may be, from the DHT, the house or who introduced it
	friend   bool           // its code is saved here: a path is kept open without the server
	searched time.Time
	misses   int
	busy     bool
	call     string // private or group
	proto    string
	lastSeen time.Time
	rtt      time.Duration
}

type directMember struct {
	Name  string `json:"callsign"`
	State string `json:"state"` // searching, ringing, connected, offline, refused, busy, mode, no_answer, left, error
	Note  string `json:"note,omitempty"`
	heard bool   // it confirmed that it is in this call, with its radio ready
	live  bool   // both sides are ready: only then the panel says "connected"
	weak  bool   // stopped answering a few seconds ago
	apart bool   // lost on the way, not hung up: keep trying to meet again
	ours  bool   // this hotspot is the one ringing it
	at    time.Time
}

type directSession struct {
	ID      string
	Group   string
	GID     string // id of the group, the same in all its members
	Proto   string
	Caller  bool
	Began   time.Time
	Joined  bool // the radio is on this call
	Ready   bool // the radio is really in our hands
	live    bool // somebody was really connected
	Members map[string]*directMember
	Talking string
	talkAt  time.Time
}

type directInvite struct {
	SID     string                 `json:"sid"`
	Type    string                 `json:"type"` // invite, accept, refuse, join, ka, bye
	Group   string                 `json:"group,omitempty"`
	GID     string                 `json:"gid,omitempty"`
	Call    string                 `json:"call,omitempty"` // in a status: private or group
	Proto   string                 `json:"proto,omitempty"`
	Members []string               `json:"members,omitempty"`
	Why     string                 `json:"why,omitempty"`
	Wait    bool                   `json:"wait,omitempty"`  // in the call, but the radio is not ready yet
	Intro   map[string]directIntro `json:"intro,omitempty"` // how to reach the others without the server
	TS      int64                  `json:"ts"`
	from    string
	at      time.Time
	first   time.Time
}

type directIntro struct {
	X    string `json:"x"`
	Addr string `json:"addr,omitempty"`
}

// directHost is what the engine needs from the rest of the hotspot.
type directHost interface {
	Proto() string
	CanUse(proto string) bool
	Policy(from string, inv directInvite) string // ask, accept, busy or refuse
	KnownKeys(name string) (ed, x string)
	TakeRadio(id, proto string, out func([]byte)) error // stops the gateway and listens in its place
	Deliver(proto string, frame []byte)
	ReleaseRadio(id string)
	Changed(event string, who string)
	Message(from string, kind byte, body []byte) // text conversation
}

type directNode struct {
	mu        sync.Mutex
	busySID   string // last call refused because the operator chose busy
	host      directHost
	times     directTimes
	keys      directKeys
	name      string
	base      string
	confirmed bool
	offers    map[string]bool
	epoch     [8]byte
	seq       uint64
	conn      *net.UDPConn
	server    *net.UDPAddr
	peers     map[string]*directPeer
	waiting   map[string]chan directCtrl
	hello     map[string]chan bool
	session   *directSession
	incoming  *directInvite
	last      string
	voiceAt   time.Time // last voice that left from here
	files     map[string]chan fileAck
	closed    chan struct{}
	useServer bool
	dht       *dhtClient
	lose      func() bool // laboratory: loses packets
	noDirect  bool        // laboratory: behaves as if the carrier blocked the direct path
}

func newDirectNode(host directHost, keys directKeys, name, server string, t directTimes, noDirect bool) (*directNode, error) {
	srv := udpAddr(server)
	if srv == nil && server != "" {
		return nil, errors.New("servidor de encontro não encontrado")
	}
	// The usual port helps two hotspots of the same house, and who opens it in the router.
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: directPort})
	if err != nil {
		if conn, err = net.ListenUDP("udp4", &net.UDPAddr{}); err != nil {
			return nil, err
		}
	}
	n := &directNode{host: host, times: t, keys: keys, name: name, base: strings.SplitN(name, "-", 2)[0], conn: conn, server: srv, noDirect: noDirect, useServer: server != "",
		peers: map[string]*directPeer{}, waiting: map[string]chan directCtrl{}, hello: map[string]chan bool{}, files: map[string]chan fileAck{}, closed: make(chan struct{}),
	}
	_, _ = rand.Read(n.epoch[:])
	n.dht = newDHT(func(b []byte, a *net.UDPAddr) { _, _ = n.conn.WriteToUDP(b, a) }, dhtBootstrap)
	go n.read()
	go n.linkLoop()
	if n.useServer {
		go n.registerLoop()
	} else {
		n.confirmed = true
	}
	go n.tick()
	return n, nil
}

func (n *directNode) Close() {
	n.Hangup()
	n.mu.Lock()
	defer n.mu.Unlock()
	select {
	case <-n.closed:
	default:
		close(n.closed)
		n.conn.Close()
	}
}

func (n *directNode) stopped() bool {
	select {
	case <-n.closed:
		return true
	default:
		return false
	}
}

func (n *directNode) toServer(m directCtrl) {
	if !n.useServer {
		return
	}
	if m.T != "relay" { // the relayed packet is already authenticated by the other hotspot
		n.keys.sign(&m)
	}
	b, _ := json.Marshal(m)
	_, _ = n.conn.WriteToUDP(b, n.server)
}

func (n *directNode) register(name string) {
	n.toServer(directCtrl{T: "reg", From: name, Ed: n.keys.edPub(), X: n.keys.xPub(), Protocol: n.host.Proto()})
}

// registerLoop keeps this hotspot available. The server says nothing to a name that is in
// use with another identity, which is what happens to the second hotspot of the same
// operator; it also says nothing when it is out of reach. So, after the time an old record
// takes to expire, all the names are asked together and the first one accepted is kept.
func (n *directNode) registerLoop() {
	waitBase := time.Now().Add(5 * n.times.register)
	for !n.stopped() {
		n.mu.Lock()
		name, ok := n.name, n.confirmed
		n.mu.Unlock()
		pause := n.times.register
		if ok || time.Now().Before(waitBase) {
			n.register(name)
			if !ok {
				pause = n.times.register / 7
			}
		} else {
			n.mu.Lock()
			n.offers = map[string]bool{}
			n.mu.Unlock()
			names := []string{n.base}
			for i := 1; i <= 9; i++ {
				names = append(names, fmt.Sprintf("%s-%d", n.base, i))
			}
			for _, x := range names {
				n.register(x)
			}
			time.Sleep(n.times.register / 7)
			n.mu.Lock()
			for _, x := range names {
				if n.offers[x] {
					n.name, n.confirmed = x, true
					for _, p := range n.peers { // the key of what is sent depends on the name
						if tx, err := directCipher(p.shared, x, p.name, n.epoch); err == nil {
							p.tx = tx
						}
					}
					break
				}
			}
			n.offers = nil
			name, ok = n.name, n.confirmed
			n.mu.Unlock()
			if ok {
				n.host.Changed("registered", name)
			}
		}
		select {
		case <-n.closed:
		case <-time.After(pause):
		}
	}
}

func (n *directNode) read() {
	buf := make([]byte, 65535)
	for {
		c, from, err := n.conn.ReadFromUDP(buf)
		if err != nil {
			if n.stopped() {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		p := buf[:c]
		if c > 0 && p[0] == '{' {
			if !n.useServer || !from.IP.Equal(n.server.IP) || from.Port != n.server.Port {
				continue
			}
			var m directCtrl
			if json.Unmarshal(p, &m) == nil {
				n.fromServer(m)
			}
			continue
		}
		if c > 0 && p[0] == 'd' {
			n.dht.handle(p, from)
			continue
		}
		if !n.noDirect {
			n.fromPeer(p, from)
		}
	}
}

func (n *directNode) fromServer(m directCtrl) {
	switch m.T {
	case "reg-ok":
		n.mu.Lock()
		if n.offers != nil {
			n.offers[m.To] = true
			n.mu.Unlock()
			return
		}
		news := !n.confirmed && m.To == n.name
		n.confirmed = n.confirmed || news
		name := n.name
		n.mu.Unlock()
		if news {
			n.host.Changed("registered", name)
		}
	case "lookup-query": // somebody wants to talk to us: answer and open the way back
		if !directNameRx.MatchString(m.From) {
			return
		}
		p := n.learn(m.From, m.Ed, m.X)
		if p == nil {
			return
		}
		n.mu.Lock()
		name := n.name
		n.mu.Unlock()
		n.toServer(directCtrl{T: "lookup-result", From: name, To: m.From, Nonce: m.Nonce, Ed: n.keys.edPub(), X: n.keys.xPub(), Protocol: n.host.Proto(), LAN: n.lan(), Busy: n.busyFor(m.From), Call: n.callFor(m.From)})
		if a := udpAddr(m.Endpoint); a != nil && !n.noDirect {
			go func() {
				for i := 0; i < 5 && !n.stopped(); i++ {
					n.sendTo(p, dkHello, []byte{0}, a)
					time.Sleep(n.times.punch / 10)
				}
			}()
		}
	case "lookup-result":
		n.mu.Lock()
		ch := n.waiting[m.Nonce]
		n.mu.Unlock()
		if ch != nil {
			select {
			case ch <- m:
			default:
			}
		}
	case "relay-data":
		if b, err := b64d(m.Packet); err == nil {
			n.fromPeer(b, nil)
		}
	}
}

// learn keeps the keys of a peer. A saved contact is only accepted with the saved keys.
func (n *directNode) learn(name, ed, x string) *directPeer {
	if ked, kx := n.host.KnownKeys(name); kx != "" && (kx != x || (ked != "" && ed != "" && ked != ed)) {
		return nil
	}
	xb, err := b64d(x)
	if err != nil {
		return nil
	}
	pub, err := ecdh.X25519().NewPublicKey(xb)
	if err != nil {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if p := n.peers[name]; p != nil && p.x == x {
		if ed != "" {
			p.ed = ed
		}
		return p
	}
	shared, err := n.keys.X.ECDH(pub)
	if err != nil {
		return nil
	}
	if n.session != nil && n.session.Members[name] != nil && n.session.Members[name].State == "connected" {
		return nil // nobody replaces a participant in the middle of the call
	}
	if len(n.peers) >= 100 { // strangers do not fill the memory
		for k := range n.peers {
			if !n.peers[k].friend && (n.session == nil || n.session.Members[k] == nil) {
				delete(n.peers, k)
			}
		}
	}
	tx, err := directCipher(shared, n.name, name, n.epoch)
	if err != nil {
		return nil
	}
	p := &directPeer{name: name, ed: ed, x: x, shared: shared, tx: tx, rx: map[[8]byte]cipher.AEAD{}, win: map[[8]byte]*replayWindow{}}
	n.peers[name] = p
	return p
}

func (n *directNode) seal(p *directPeer, kind byte, body []byte) []byte {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.seq++
	return directSeal(p.tx, directHeader{kind: kind, epoch: n.epoch, seq: n.seq, from: n.name, to: p.name}, body)
}

func (n *directNode) sendTo(p *directPeer, kind byte, body []byte, a *net.UDPAddr) {
	n.write(p, n.seal(p, kind, body), a)
}

func (n *directNode) write(p *directPeer, raw []byte, a *net.UDPAddr) {
	n.mu.Lock()
	lose := n.lose
	n.mu.Unlock()
	if lose != nil && lose() {
		return
	}
	if a != nil {
		_, _ = n.conn.WriteToUDP(raw, a)
		return
	}
	n.mu.Lock()
	name := n.name
	n.mu.Unlock()
	n.toServer(directCtrl{T: "relay", From: name, To: p.name, Packet: b64e(raw)})
}

// send uses the direct path when there is one, and the server otherwise.
func (n *directNode) send(p *directPeer, kind byte, body []byte) {
	n.mu.Lock()
	a := p.addr
	n.mu.Unlock()
	n.sendTo(p, kind, body, a)
}

func (n *directNode) control(p *directPeer, m directInvite) {
	m.TS = time.Now().Unix()
	b, _ := json.Marshal(m)
	n.send(p, dkCtrl, b)
}

func (n *directNode) fromPeer(raw []byte, from *net.UDPAddr) {
	h, err := directParse(raw)
	if err != nil {
		return
	}
	n.mu.Lock()
	p := n.peers[h.from]
	if p == nil || h.to != n.name {
		n.mu.Unlock()
		return
	}
	a := p.rx[h.epoch]
	if a == nil {
		if a, err = directCipher(p.shared, h.from, h.to, h.epoch); err != nil {
			n.mu.Unlock()
			return
		}
	}
	body, err := a.Open(nil, directNonce(h.seq), raw[h.size:], raw[:h.size])
	if err != nil {
		n.mu.Unlock()
		return
	}
	if p.win[h.epoch] == nil {
		if len(p.win) >= 8 {
			p.rx, p.win = map[[8]byte]cipher.AEAD{}, map[[8]byte]*replayWindow{}
		}
		p.rx[h.epoch], p.win[h.epoch] = a, &replayWindow{}
	}
	if !p.win[h.epoch].accept(h.seq) {
		n.mu.Unlock()
		return
	}
	p.lastSeen = time.Now()
	if from != nil && (h.kind == dkHello || h.kind == dkAck) {
		p.addr, p.misses = from, 0
	} else if from == nil && (h.kind == dkCtrl || h.kind == dkVoice) {
		p.addr = nil // the other side gave up the direct path: answer the same way
	}
	ch := n.hello[p.name]
	n.mu.Unlock()

	switch h.kind {
	case dkHello:
		n.sendTo(p, dkAck, body, from)
		if from != nil { // the way in is open; make sure the way out is as well
			signalHello(ch, true)
		}
	case dkAck:
		signalHello(ch, from != nil)
	case dkCtrl:
		var m directInvite
		if json.Unmarshal(body, &m) == nil {
			if age := time.Since(time.Unix(m.TS, 0)); age < 3*time.Minute && age > -3*time.Minute {
				m.from = p.name
				n.onControl(p, m)
			}
		}
	case dkVoice:
		n.onVoice(p.name, body)
	case dkFileAck:
		n.onFileAck(p.name, body)
	case dkText, dkTextAck, dkRead, dkGroup, dkFile, dkFileData:
		n.host.Message(p.name, h.kind, body)
	}
}

func signalHello(ch chan bool, direct bool) {
	if ch != nil {
		select {
		case ch <- direct:
		default:
		}
	}
}

func (n *directNode) lookup(name string) (directCtrl, error) {
	var nb [12]byte
	_, _ = rand.Read(nb[:])
	nonce, ch := b64e(nb[:]), make(chan directCtrl, 1)
	n.mu.Lock()
	n.waiting[nonce] = ch
	me := n.name
	n.mu.Unlock()
	defer func() { n.mu.Lock(); delete(n.waiting, nonce); n.mu.Unlock() }()
	for i := 0; i < 3; i++ {
		n.toServer(directCtrl{T: "lookup", From: me, To: name, Nonce: nonce, Ed: n.keys.edPub(), X: n.keys.xPub()})
		select {
		case m := <-ch:
			if m.Error != "" {
				return m, errDirectOffline
			}
			if m.From != name || !m.genuine() {
				return m, errors.New("resposta não autenticada")
			}
			return m, nil
		case <-n.closed:
			return directCtrl{}, errDirectOffline
		case <-time.After(n.times.relay / 3):
		}
	}
	return directCtrl{}, errDirectOffline
}

var (
	errDirectOffline = errors.New("offline")
	errDirectKeys    = errors.New("a identidade desta estação mudou; se for ela mesma, apague o contato e adicione de novo")
)

// busyFor tells whether this hotspot is in a call, but not to who is blocked.
func (n *directNode) busyFor(who string) bool {
	n.mu.Lock()
	in := n.session != nil || n.incoming != nil
	n.mu.Unlock()
	policy := n.host.Policy(who, directInvite{})
	return policy == "busy" || (in && policy != "refuse")
}

// callKind says whether this hotspot is really talking in a Direct call, and of which kind.
func (n *directNode) callKind() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case n.session == nil || !n.session.live:
		return ""
	case n.session.Group != "":
		return "group"
	}
	return "private"
}

// callFor is callKind for who asks, but not for who is blocked.
func (n *directNode) callFor(who string) string {
	if n.host.Policy(who, directInvite{}) == "refuse" {
		return ""
	}
	return n.callKind()
}

func knownCall(s string) string {
	if s == "private" || s == "group" {
		return s
	}
	return ""
}

func (n *directNode) status(name string) (online, busy bool, proto string) {
	online, busy, proto, _ = n.fullStatus(name)
	return
}

// fullStatus asks the hotspot of a contact whether it is there, and whether it is in a call.
func (n *directNode) fullStatus(name string) (online, busy bool, proto, call string) {
	if n.useServer {
		if m, err := n.lookup(name); err == nil {
			return true, m.Busy, knownMode(m.Protocol), knownCall(m.Call)
		}
	}
	p := n.linked(name)
	if p == nil {
		return false, false, "", ""
	}
	asked := time.Now()
	n.control(p, directInvite{Type: "status?"})
	for time.Since(asked) < n.times.relay/2 && !n.stopped() {
		time.Sleep(20 * time.Millisecond)
		n.mu.Lock()
		seen := p.lastSeen.After(asked)
		n.mu.Unlock()
		if seen {
			time.Sleep(20 * time.Millisecond)
			n.mu.Lock()
			defer n.mu.Unlock()
			return true, p.busy, p.proto, p.call
		}
	}
	return false, false, "", ""
}

// knownMode does not let any text from the other side reach the panel.
func knownMode(s string) string {
	switch s = strings.ToUpper(s); s {
	case "DMR", "DSTAR", "YSF", "P25", "NXDN", "M17", "FM", "POCSAG":
		return s
	}
	return ""
}

// linked answers whether there is an open direct path right now.
func (n *directNode) linked(name string) *directPeer {
	n.mu.Lock()
	defer n.mu.Unlock()
	if p := n.peers[name]; p != nil && p.addr != nil && time.Since(p.lastSeen) < n.times.link*2+n.times.ka {
		return p
	}
	return nil
}

// reach finds the peer and opens the best path to it.
func (n *directNode) reach(name string) (*directPeer, error) {
	if p := n.linked(name); p != nil {
		if n.knock(p, nil, n.times.punch/3) {
			return p, nil
		}
	}
	var why error = errDirectOffline
	if n.useServer {
		p, err := n.reachByServer(name)
		if err == nil {
			return p, nil
		}
		why = err
	}
	// Known by its code or introduced by somebody in the call.
	n.mu.Lock()
	p := n.peers[name]
	n.mu.Unlock()
	if p == nil || n.noDirect || why == errDirectKeys {
		return nil, why
	}
	for end := time.Now().Add(n.times.ring / 2); time.Now().Before(end) && !n.stopped(); {
		n.mu.Lock()
		if p.friend && time.Since(p.searched) > n.times.search/4 {
			p.searched = time.Time{} // look again now
		}
		n.mu.Unlock()
		if n.knock(p, nil, n.times.punch) {
			return p, nil
		}
	}
	return nil, why
}

// quick is reach without insisting, for the text that may wait.
func (n *directNode) quick(name string) (*directPeer, error) {
	if p := n.linked(name); p != nil {
		return p, nil
	}
	if n.useServer {
		return n.reachByServer(name)
	}
	return nil, errDirectOffline
}

// knock says hello to all the addresses where the peer may be and waits for an answer.
func (n *directNode) knock(p *directPeer, more []*net.UDPAddr, wait time.Duration) bool {
	ch := make(chan bool, 4)
	n.mu.Lock()
	n.hello[p.name] = ch
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		if n.hello[p.name] == ch {
			delete(n.hello, p.name)
		}
		n.mu.Unlock()
	}()
	begin := time.Now()
	for time.Since(begin) < wait && !n.stopped() {
		n.greet(p, more)
		select {
		case direct := <-ch:
			if direct {
				n.mu.Lock()
				p.rtt = time.Since(begin)
				n.mu.Unlock()
				return true
			}
		case <-time.After(n.times.punch / 12):
		}
	}
	return false
}

func (n *directNode) greet(p *directPeer, more []*net.UDPAddr) {
	n.mu.Lock()
	to := append(append([]*net.UDPAddr(nil), more...), p.try...)
	if p.addr != nil {
		to = append(to, p.addr)
	}
	n.mu.Unlock()
	for _, a := range to {
		if a != nil {
			n.sendTo(p, dkHello, []byte{1}, a)
		}
	}
}

func (n *directNode) reachByServer(name string) (*directPeer, error) {
	m, err := n.lookup(name)
	if err != nil {
		return nil, err
	}
	p := n.learn(name, m.Ed, m.X)
	if p == nil {
		return nil, errDirectKeys
	}
	if !n.noDirect && n.knock(p, []*net.UDPAddr{udpAddr(m.LAN), udpAddr(m.Endpoint)}, n.times.punch) { // same house first
		return p, nil
	}
	ch := make(chan bool, 4)
	n.mu.Lock()
	n.hello[name] = ch
	p.addr = nil
	n.mu.Unlock()
	defer func() { n.mu.Lock(); delete(n.hello, name); n.mu.Unlock() }()
	for i := 0; i < 3; i++ {
		n.sendTo(p, dkHello, []byte{2}, nil)
		select {
		case <-ch:
			return p, nil
		case <-time.After(n.times.relay / 3):
		}
	}
	return nil, errDirectOffline
}

// friends tells the engine whose codes are saved: paths to them are kept open.
func (n *directNode) friends(keys map[string]string) {
	for name, x := range keys {
		if name == n.name {
			continue
		}
		if p := n.learn(name, "", x); p != nil {
			n.mu.Lock()
			p.friend = true
			n.mu.Unlock()
		}
	}
	n.mu.Lock()
	for name, p := range n.peers {
		if p.friend && keys[name] != p.x {
			p.friend = false
		}
	}
	n.mu.Unlock()
}

func addTry(p *directPeer, a *net.UDPAddr) {
	for _, x := range p.try {
		if x.String() == a.String() {
			return
		}
	}
	if p.try = append(p.try, a); len(p.try) > 6 {
		p.try = p.try[1:]
	}
}

// linkLoop keeps the paths to the friends open and looks in the DHT for the missing ones.
func (n *directNode) linkLoop() {
	house := &net.UDPAddr{IP: net.IPv4bcast, Port: directPort}
	for round := 0; !n.stopped(); round++ {
		n.mu.Lock()
		var greet, search []*directPeer
		now := time.Now()
		for _, p := range n.peers {
			if !p.friend || n.noDirect {
				continue
			}
			if p.addr != nil && now.Sub(p.lastSeen) > n.times.link*2+n.times.ka {
				p.addr = nil
			}
			if p.addr != nil {
				if now.Sub(p.lastSeen) > n.times.link {
					greet = append(greet, p)
				}
				continue
			}
			greet = append(greet, p)
			// After some misses, less often: it is probably turned off.
			wait := n.times.search * time.Duration(1+minInt(p.misses/5, 4))
			if p.misses < 4 {
				wait = n.times.search / 4
			}
			if now.Sub(p.searched) > wait {
				p.searched = now
				if p.misses++; p.misses%5 == 0 {
					p.try = nil // old addresses
				}
				search = append(search, p)
			}
		}
		n.mu.Unlock()
		for _, p := range greet {
			if round%5 == 0 {
				n.greet(p, []*net.UDPAddr{house})
			} else {
				n.greet(p, nil)
			}
		}
		for _, p := range search {
			go func(p *directPeer) {
				// Around the change of the meeting place the old one is also visited.
				for i, at := range []time.Time{now, now.Add(-20 * time.Minute)} {
					h := pairHash(p.shared, at)
					if i > 0 && h == pairHash(p.shared, now) {
						break
					}
					n.dht.meet(h, i == 0, func(a *net.UDPAddr) {
						n.mu.Lock()
						addTry(p, a)
						n.mu.Unlock()
						n.sendTo(p, dkHello, []byte{1}, a)
					})
				}
			}(p)
		}
		select {
		case <-n.closed:
		case <-time.After(n.times.link / 5):
		}
	}
}

// ---- Calls ------------------------------------------------------------------

// Call rings one person, or everybody in a group. gid is the id of the group.
func (n *directNode) Call(names []string, group string, gid ...string) error {
	proto := n.host.Proto()
	if _, ok := directModes[proto]; !ok {
		return errors.New("a chamada direta funciona em DMR, D-Star e C4FM; ative um deles em Protocolos")
	}
	groupID := strings.Join(gid, "")
	n.mu.Lock()
	if n.session != nil {
		n.mu.Unlock()
		return errors.New("você já está em uma chamada")
	}
	if !n.confirmed {
		n.mu.Unlock()
		return errors.New("o hotspot ainda não está disponível para chamadas; confira a internet")
	}
	var id [8]byte
	_, _ = rand.Read(id[:])
	s := &directSession{ID: hex.EncodeToString(id[:]), Group: group, GID: groupID, Proto: proto, Caller: true, Began: time.Now(), Members: map[string]*directMember{}}
	for _, x := range names {
		if x = strings.ToUpper(strings.TrimSpace(x)); directNameRx.MatchString(x) && x != n.name {
			s.Members[x] = &directMember{Name: x, State: "searching", ours: true}
		}
	}
	switch {
	case len(s.Members) == 0:
		n.mu.Unlock()
		return errors.New("informe o indicativo de outra estação")
	case len(s.Members) >= directMaxPeople:
		n.mu.Unlock()
		return fmt.Errorf("são no máximo %d pessoas por chamada, contando você", directMaxPeople)
	}
	all := []string{n.name}
	for k := range s.Members {
		all = append(all, k)
	}
	n.session, n.incoming, n.last = s, nil, ""
	n.mu.Unlock()
	for _, x := range all[1:] {
		go n.ring(s, x, directInvite{SID: s.ID, Type: "invite", Group: group, GID: groupID, Proto: proto, Members: all}, false)
	}
	n.host.Changed("calling", "")
	return nil
}

// gone says that this person is no longer in the call nor being called.
func (m *directMember) gone() bool {
	return m.State != "connected" && m.State != "ringing" && m.State != "searching"
}

// Invite brings one more person into the group call that is going on. Any participant can.
func (n *directNode) Invite(name string) error {
	name = strings.ToUpper(strings.TrimSpace(name))
	n.mu.Lock()
	s := n.session
	if s == nil || s.Group == "" || !s.live {
		n.mu.Unlock()
		return errors.New("só dá para adicionar alguém durante uma chamada em grupo")
	}
	if !directNameRx.MatchString(name) || name == n.name {
		n.mu.Unlock()
		return errors.New("indicativo inválido")
	}
	if m := s.Members[name]; m != nil && !m.gone() {
		n.mu.Unlock()
		return errors.New("esta estação já está na chamada")
	}
	all := []string{n.name}
	for x, m := range s.Members {
		if !m.gone() {
			all = append(all, x)
		}
	}
	if len(all) >= directMaxPeople {
		n.mu.Unlock()
		return fmt.Errorf("são no máximo %d pessoas por chamada, contando você", directMaxPeople)
	}
	s.roomLocked()
	s.Members[name] = &directMember{Name: name, State: "searching", ours: true}
	inv := directInvite{SID: s.ID, Type: "invite", Group: s.Group, GID: s.GID, Proto: s.Proto, Members: append(all, name)}
	n.mu.Unlock()
	go n.ring(s, name, inv, true)
	n.host.Changed("member", name)
	return nil
}

// roomLocked forgets who has already left when the list of the call is full.
func (s *directSession) roomLocked() {
	for x, m := range s.Members {
		if len(s.Members) >= directMaxPeople-1 && m.gone() {
			delete(s.Members, x)
		}
	}
}

// expect shows who is being called by another participant.
func (n *directNode) expect(s *directSession, from string, names []string) {
	var news []string
	n.mu.Lock()
	if f := s.Members[from]; n.session == s && s.Group != "" && f != nil && f.State == "connected" {
		for _, x := range names {
			if x == n.name || !directNameRx.MatchString(x) || (s.Members[x] != nil && !s.Members[x].gone()) {
				continue
			}
			delete(s.Members, x)
			if s.roomLocked(); len(s.Members) < directMaxPeople-1 {
				s.Members[x] = &directMember{Name: x, State: "ringing", at: time.Now()}
				news = append(news, x)
			}
		}
	}
	n.mu.Unlock()
	for _, x := range news {
		n.host.Changed("member", x)
	}
}

func (n *directNode) setMember(s *directSession, name, state, note string) {
	n.mu.Lock()
	m := s.Members[name]
	live := n.session == s && m != nil && m.State != state
	switch state { // the search may end after the station has already joined by itself
	case "ringing", "offline", "error", "no_answer":
		live = live && m.State != "connected"
	}
	if live {
		m.State, m.Note, m.at = state, note, time.Now()
		m.heard, m.live, m.weak = false, false, false
		m.apart = state == "no_answer" && !m.ours
	}
	n.mu.Unlock()
	if live {
		n.host.Changed("member", name)
	}
}

// heard notes that the other side confirmed it is in the call and ready to talk.
func (n *directNode) heard(s *directSession, name string) {
	n.mu.Lock()
	m := s.Members[name]
	news := n.session == s && m != nil && m.State == "connected" && !m.heard
	if news {
		m.heard = true
	}
	n.mu.Unlock()
	if news {
		n.goLive(s)
	}
}

// goLive announces the connection once for each person, when the two radios are ready.
func (n *directNode) goLive(s *directSession) {
	var who []string
	n.mu.Lock()
	if n.session == s && s.Ready {
		for x, m := range s.Members {
			if m.State == "connected" && m.heard && !m.live {
				m.live, s.live = true, true
				who = append(who, x)
			}
		}
	}
	group := s.Group
	n.mu.Unlock()
	for _, x := range who {
		if group != "" {
			n.host.Changed("live-group", group)
		} else {
			n.host.Changed("live", x)
		}
	}
}

// presence tells one person that we are in the call, and whether the radio is ready.
func (n *directNode) presence(s *directSession, p *directPeer, kind string) {
	n.mu.Lock()
	wait := !s.Ready
	n.mu.Unlock()
	n.control(p, directInvite{SID: s.ID, Type: kind, Wait: wait})
}

func (n *directNode) memberState(s *directSession, name string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.session != s || s.Members[name] == nil {
		return "gone"
	}
	return s.Members[name].State
}

// ring insists on the invitation until there is an answer.
// When the call is already going on (more), the others are told how to meet the new one.
func (n *directNode) ring(s *directSession, name string, inv directInvite, more bool) {
	p, err := n.reach(name)
	if err != nil {
		if err == errDirectOffline {
			n.setMember(s, name, "offline", "")
		} else {
			n.setMember(s, name, "error", err.Error())
		}
		return
	}
	if n.memberState(s, name) != "searching" {
		return
	}
	n.setMember(s, name, "ringing", "")
	for t := time.Now(); time.Since(t) < n.times.ring; {
		if n.memberState(s, name) != "ringing" {
			return
		}
		inv.Intro = n.introduce(s)
		n.control(p, inv)
		if more { // the others see who is being called, without who has left meanwhile
			inv.Members = n.present(s)
			for _, q := range n.connected(s) {
				n.control(q, inv)
			}
		}
		time.Sleep(n.times.tick * 2)
	}
	if n.memberState(s, name) == "ringing" {
		n.setMember(s, name, "no_answer", "")
		n.control(p, directInvite{SID: s.ID, Type: "bye"})
	}
}

// connected are the peers who are in the call now.
func (n *directNode) connected(s *directSession) []*directPeer {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []*directPeer
	for x, m := range s.Members {
		if p := n.peers[x]; p != nil && m.State == "connected" {
			out = append(out, p)
		}
	}
	return out
}

// present are the names of who is in the call or being called, this hotspot included.
func (n *directNode) present(s *directSession) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := []string{n.name}
	for x, m := range s.Members {
		if !m.gone() {
			out = append(out, x)
		}
	}
	return out
}

// introduce gives each one invited the keys and addresses of the others.
func (n *directNode) introduce(s *directSession) map[string]directIntro {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(s.Members) < 2 {
		return nil
	}
	out := map[string]directIntro{}
	for x := range s.Members {
		if p := n.peers[x]; p != nil {
			i := directIntro{X: p.x}
			if p.addr != nil {
				i.Addr = p.addr.String()
			}
			out[x] = i
		}
	}
	return out
}

func (n *directNode) meetOthers(m directInvite) {
	for x, i := range m.Intro {
		if len(m.Intro) > directMaxPeople || !directNameRx.MatchString(x) || x == n.name {
			continue
		}
		if p := n.learn(x, "", i.X); p != nil {
			if a := udpAddr(i.Addr); a != nil {
				n.mu.Lock()
				addTry(p, a)
				n.mu.Unlock()
				n.greet(p, nil)
			}
		}
	}
}

func (n *directNode) onControl(p *directPeer, m directInvite) {
	n.mu.Lock()
	s := n.session
	mine := s != nil && s.ID == m.SID
	inc := n.incoming
	n.mu.Unlock()
	switch m.Type {
	case "status?":
		why := ""
		if n.busyFor(p.name) {
			why = "busy"
		}
		n.control(p, directInvite{Type: "status", Why: why, Proto: n.host.Proto(), Call: n.callFor(p.name)})
	case "status":
		n.mu.Lock()
		p.busy, p.proto, p.call = m.Why == "busy", knownMode(m.Proto), knownCall(m.Call)
		n.mu.Unlock()
	case "invite":
		if len(m.Members) > directMaxPeople || directModes[m.Proto].host == 0 {
			return
		}
		switch {
		case mine:
			n.meetOthers(m)
			n.expect(s, p.name, m.Members)
			n.presence(s, p, "accept")
		case s != nil || (inc != nil && inc.SID != m.SID):
			n.control(p, directInvite{SID: m.SID, Type: "refuse", Why: "busy"})
		case !n.host.CanUse(m.Proto):
			n.control(p, directInvite{SID: m.SID, Type: "refuse", Why: "mode"})
		case inc != nil:
			n.mu.Lock()
			if n.incoming != nil {
				n.incoming.at = time.Now()
			}
			n.mu.Unlock()
			if inc.from == p.name {
				n.meetOthers(m)
			}
		default:
			policy := n.host.Policy(p.name, m)
			if policy == "refuse" {
				n.control(p, directInvite{SID: m.SID, Type: "refuse", Why: "refused"})
				return
			}
			if policy == "busy" { // chosen by the operator: it is told once as a missed call
				n.control(p, directInvite{SID: m.SID, Type: "refuse", Why: "busy"})
				n.mu.Lock()
				news := n.busySID != m.SID
				n.busySID = m.SID
				n.mu.Unlock()
				if news {
					n.host.Changed("missed", p.name)
				}
				return
			}
			n.meetOthers(m)
			m.at, m.first = time.Now(), time.Now()
			n.mu.Lock()
			n.incoming = &m
			n.mu.Unlock()
			n.host.Changed("incoming", p.name)
			if policy == "accept" {
				go func() { _ = n.Answer(true) }()
			}
		}
	case "accept", "join":
		if !mine {
			return
		}
		n.mu.Lock()
		mem := s.Members[p.name]
		known := mem != nil && mem.State == "connected"
		first := !s.Joined
		s.Joined = true
		if mem == nil {
			s.roomLocked()
		}
		if mem == nil && len(s.Members) < directMaxPeople-1 {
			s.Members[p.name] = &directMember{Name: p.name}
		}
		n.mu.Unlock()
		n.setMember(s, p.name, "connected", "")
		if !m.Wait {
			n.heard(s, p.name)
		}
		if first {
			go func() { _ = n.takeRadio(s) }() // stopping the gateway takes a moment
		}
		if m.Type == "join" && !known {
			n.presence(s, p, "accept")
		}
	case "refuse":
		if mine {
			state := "refused"
			if m.Why == "busy" || m.Why == "mode" {
				state = m.Why
			}
			n.setMember(s, p.name, state, "")
		}
	case "ka":
		if !mine { // it did not hear our goodbye
			n.control(p, directInvite{SID: m.SID, Type: "bye"})
		} else if !m.Wait {
			n.heard(s, p.name)
		}
	case "bye":
		if mine {
			n.setMember(s, p.name, "left", "")
			return
		}
		n.mu.Lock()
		gone := n.incoming != nil && n.incoming.SID == m.SID && n.incoming.from == p.name
		if gone {
			n.incoming = nil
		}
		n.mu.Unlock()
		if gone {
			n.host.Changed("missed", p.name)
		}
	}
}

func knownGID(id string) string {
	if fileIDRx.MatchString(id) {
		return id
	}
	return ""
}

// Answer accepts or refuses the call that is ringing here.
func (n *directNode) Answer(yes bool) error {
	n.mu.Lock()
	inv := n.incoming
	n.incoming = nil
	if inv == nil {
		n.mu.Unlock()
		return errors.New("a chamada já terminou")
	}
	p := n.peers[inv.from]
	if !yes || p == nil {
		n.mu.Unlock()
		if p != nil {
			n.control(p, directInvite{SID: inv.SID, Type: "refuse", Why: "refused"})
		}
		n.host.Changed("refused", inv.from)
		return nil
	}
	s := &directSession{ID: inv.SID, Group: inv.Group, GID: knownGID(inv.GID), Proto: inv.Proto, Began: time.Now(), Joined: true, Members: map[string]*directMember{}}
	for _, x := range append([]string{inv.from}, inv.Members...) {
		if directNameRx.MatchString(x) && x != n.name {
			s.Members[x] = &directMember{Name: x, State: "searching"}
		}
	}
	n.session, n.last = s, ""
	n.mu.Unlock()
	n.host.Changed("calling", inv.from)
	if err := n.takeRadio(s); err != nil {
		n.control(p, directInvite{SID: inv.SID, Type: "refuse", Why: "mode"})
		return err
	}
	n.mu.Lock()
	p.lastSeen = time.Now()
	n.mu.Unlock()
	n.setMember(s, inv.from, "connected", "")
	n.control(p, directInvite{SID: s.ID, Type: "accept"})
	for _, x := range inv.Members {
		if x != inv.from && n.memberState(s, x) == "searching" {
			go func(x string) { // whoever has already accepted answers this
				q, err := n.reach(x)
				if err != nil {
					n.setMember(s, x, "offline", "")
					return
				}
				n.setMember(s, x, "ringing", "")
				// One packet may get lost, and without it these two would never hear each other.
				for t := time.Now(); time.Since(t) < n.times.ring && n.memberState(s, x) == "ringing"; time.Sleep(n.times.tick * 2) {
					n.control(q, directInvite{SID: s.ID, Type: "join"})
				}
			}(x)
		}
	}
	return nil
}

func (n *directNode) takeRadio(s *directSession) error {
	err := n.host.TakeRadio(s.ID, s.Proto, n.radioOut)
	if err != nil {
		n.end(s, err.Error(), true)
		return err
	}
	n.mu.Lock()
	over := n.session != s
	n.mu.Unlock()
	if over { // ended while the radio was being prepared
		n.host.ReleaseRadio(s.ID)
		return errors.New("a chamada já terminou")
	}
	n.mu.Lock()
	s.Ready = true
	var in []*directPeer
	for x, m := range s.Members {
		if p := n.peers[x]; p != nil && m.State == "connected" {
			in = append(in, p)
		}
	}
	n.mu.Unlock()
	for _, p := range in {
		n.presence(s, p, "ka") // they are waiting for this to show "connected"
	}
	n.goLive(s)
	n.host.Changed("radio", "")
	return nil
}

func (n *directNode) Hangup() {
	n.mu.Lock()
	s := n.session
	n.mu.Unlock()
	if s != nil {
		n.end(s, "", true)
	}
}

func (n *directNode) end(s *directSession, why string, goodbye bool) {
	n.mu.Lock()
	if n.session != s {
		n.mu.Unlock()
		return
	}
	n.session, n.last = nil, why
	joined, live, group, gid := s.Joined, s.live, s.Group, s.GID
	var with []string
	for x := range s.Members {
		with = append(with, x)
	}
	var who []*directPeer
	for x, m := range s.Members {
		if p := n.peers[x]; p != nil && (m.State == "connected" || m.State == "ringing") {
			who = append(who, p)
		}
	}
	n.mu.Unlock()
	if goodbye {
		for i := 0; i < 2; i++ {
			for _, p := range who {
				n.control(p, directInvite{SID: s.ID, Type: "bye"})
			}
		}
	}
	if live { // what was exchanged in private ends with the call
		if group != "" {
			n.host.Changed("erase-group", nonEmpty(gid, group))
		} else {
			for _, x := range with {
				n.host.Changed("erase", x)
			}
		}
	}
	n.host.Changed("ending", "") // the page knows now; giving back the radio takes seconds
	if joined {
		n.host.ReleaseRadio(s.ID)
	}
	n.host.Changed("ended", why)
}

// tick keeps the paths open and notices who disappeared.
func (n *directNode) tick() {
	lastKA := time.Now()
	for {
		select {
		case <-n.closed:
			return
		case <-time.After(n.times.tick):
		}
		n.mu.Lock()
		now := time.Now()
		var missed string
		if n.incoming != nil && now.Sub(n.incoming.at) > n.times.tick*8 {
			missed, n.incoming = n.incoming.from, nil
		}
		s := n.session
		var alive []*directPeer
		var lost, shaky []string
		pending := 0
		if s != nil {
			if s.Talking != "" && now.Sub(s.talkAt) > directFloor { // the end of the transmission got lost
				s.Talking = ""
				shaky = append(shaky, "")
			}
			for x, m := range s.Members {
				p := n.peers[x]
				switch m.State {
				case "searching":
					pending++
				case "ringing":
					if m.ours || now.Sub(s.Began) < n.times.ring || now.Sub(m.at) < n.times.ring {
						pending++
					} else {
						m.State, m.apart, m.at = "no_answer", true, now
					}
				case "connected":
					if p == nil || now.Sub(p.lastSeen) > n.times.lost {
						lost = append(lost, x)
					} else {
						if now.Sub(p.lastSeen) > n.times.ka*2 {
							p.addr = nil // the direct path went silent: go through the server
						}
						alive = append(alive, p)
						if weak := now.Sub(p.lastSeen) > n.times.ka*5/2; weak != m.weak {
							m.weak = weak
							shaky = append(shaky, x)
						}
					}
				}
			}
		}
		n.mu.Unlock()
		if missed != "" {
			n.host.Changed("missed", missed)
		}
		if s == nil {
			continue
		}
		for _, x := range shaky {
			n.host.Changed("talking", x)
		}
		for _, x := range lost {
			n.setMember(s, x, "left", "perdeu a conexão")
			n.mu.Lock()
			if m := s.Members[x]; m != nil && m.State == "left" {
				m.apart = true
			}
			n.mu.Unlock()
		}
		if len(alive) == 0 && pending == 0 {
			n.end(s, n.reason(s), false)
			continue
		}
		if now.Sub(lastKA) >= n.times.ka {
			lastKA = now
			for _, p := range alive {
				n.presence(s, p, "ka")
			}
			for _, p := range n.apart(s) {
				n.control(p, directInvite{SID: s.ID, Type: "join"})
			}
		}
	}
}

// apart are the people of a group who lost each other while the call goes on. Who really
// left does not answer the packet that this list receives.
func (n *directNode) apart(s *directSession) []*directPeer {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []*directPeer
	for x, m := range s.Members {
		if p := n.peers[x]; p != nil && s.Group != "" && m.apart && m.gone() && time.Since(m.at) < 30*n.times.ka {
			if n.useServer {
				p.addr = nil
			}
			out = append(out, p)
		}
	}
	return out
}

var directReasons = map[string]string{"offline": "não está disponível para chamadas agora", "refused": "recusou a chamada", "busy": "está ocupado agora",
	"mode": "não tem este modo configurado", "no_answer": "não atendeu", "left": "saiu da chamada"}

func (n *directNode) reason(s *directSession) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	for x, m := range s.Members {
		if t := directReasons[m.State]; t != "" {
			out = append(out, x+" "+t)
		} else if m.Note != "" {
			out = append(out, x+": "+m.Note)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

// ---- Voice ------------------------------------------------------------------

func (n *directNode) radioOut(frame []byte) {
	n.mu.Lock()
	s := n.session
	var to []*directPeer
	if s != nil {
		if ok, _ := directFrame(s.Proto, frame); ok {
			for x, m := range s.Members {
				if p := n.peers[x]; p != nil && m.State == "connected" {
					to = append(to, p)
				}
			}
			if len(to) > 0 {
				n.voiceAt = time.Now()
			}
		}
	}
	n.mu.Unlock()
	if len(to) == 0 {
		return
	}
	id, _ := hex.DecodeString(s.ID)
	body := append(id, frame...)
	for _, p := range to {
		// Each frame goes twice, 10 ms apart. The second copy is thrown away by the replay
		// window, unless the first one was lost on the way.
		n.mu.Lock()
		p, a := p, p.addr
		n.mu.Unlock()
		raw := n.seal(p, dkVoice, body)
		n.write(p, raw, a)
		time.AfterFunc(10*time.Millisecond, func() { n.write(p, raw, a) })
	}
}

const directFloor = 1200 * time.Millisecond

func (n *directNode) onVoice(from string, body []byte) {
	if len(body) < 9 {
		return
	}
	id, frame := hex.EncodeToString(body[:8]), body[8:]
	n.mu.Lock()
	s := n.session
	if s == nil || s.ID != id || !s.Joined || s.Members[from] == nil || s.Members[from].State != "connected" {
		n.mu.Unlock()
		return
	}
	ok, end := directFrame(s.Proto, frame)
	if !ok || (s.Talking != "" && s.Talking != from && time.Since(s.talkAt) < directFloor) { // one voice at a time
		n.mu.Unlock()
		return
	}
	news := (s.Talking != from && !end) || (end && s.Talking != "")
	s.Talking, s.talkAt = from, time.Now()
	if end {
		s.Talking = ""
	}
	n.mu.Unlock()
	n.heard(s, from)
	n.host.Deliver(s.Proto, frame)
	if news {
		n.host.Changed("talking", from)
	}
}

// Snapshot is what the panel shows.
func (n *directNode) Snapshot() map[string]any {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := map[string]any{"state": "idle", "name": n.name, "available": n.confirmed, "last": n.last}
	if i := n.incoming; i != nil {
		out["state"], out["incoming"] = "incoming", map[string]any{"from": i.from, "group": i.Group, "protocol": i.Proto, "people": len(i.Members), "since": i.first.UTC().Format(time.RFC3339)}
	}
	if s := n.session; s != nil {
		list := []map[string]any{}
		names := []string{}
		for x := range s.Members {
			names = append(names, x)
		}
		sort.Strings(names)
		on := 0
		for _, x := range names {
			m := s.Members[x]
			state := m.State
			if state == "connected" && !m.live {
				state = "joining"
			}
			row := map[string]any{"callsign": x, "state": state, "weak": m.weak, "note": m.Note, "talking": s.Talking == x && time.Since(s.talkAt) < directFloor}
			if p := n.peers[x]; p != nil && m.State == "connected" {
				if m.live {
					on++
				}
				row["path"] = "server"
				if p.addr != nil {
					row["path"] = "direct"
				}
			}
			list = append(list, row)
		}
		out["state"] = "calling"
		if on > 0 {
			out["state"] = "active"
		}
		out["group_id"], out["people"] = s.GID, 1
		for _, m := range s.Members {
			if !m.gone() {
				out["people"] = out["people"].(int) + 1
			}
		}
		out["group"], out["protocol"], out["members"], out["since"] = s.Group, s.Proto, list, s.Began.UTC().Format(time.RFC3339)
	}
	return out
}

// lan is the address inside the house, for two hotspots behind the same router.
func (n *directNode) lan() string {
	if ip := activePrimaryIPv4(); ip != nil {
		return fmt.Sprintf("%s:%d", ip, n.conn.LocalAddr().(*net.UDPAddr).Port)
	}
	return ""
}
