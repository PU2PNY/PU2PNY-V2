package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Direct calls, part 3: contacts, groups, the radio side and the panel.

type directContact struct {
	Callsign string `json:"callsign"`
	Name     string `json:"name,omitempty"`
	Ed       string `json:"ed,omitempty"` // identity, kept on the first conversation
	X        string `json:"x,omitempty"`
	online   bool
	busy     bool
	call     string // private or group
	proto    string // mode on the air there, when it told us
	checked  time.Time
}

// directGroup is the same in all its members. Members includes who owns it.
type directGroup struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Owner   string            `json:"owner"`
	Members []string          `json:"members"`
	Keys    map[string]string `json:"keys,omitempty"` // public keys, so that all can meet without the server
}

func (g *directGroup) has(x string) bool {
	for _, m := range g.Members {
		if m == x {
			return true
		}
	}
	return false
}

type directMissed struct {
	Callsign string `json:"callsign"`
	At       string `json:"at"`
}

type directStore struct {
	Enabled      bool            `json:"enabled"`
	Busy         bool            `json:"busy"`          // chosen by the operator: seen as busy, does not ring
	OnlyContacts bool            `json:"only_contacts"` // strangers cannot call nor write
	NoServer     bool            `json:"no_server"`
	Auto         bool            `json:"auto_contacts"` // contacts are answered without asking
	Contacts     []directContact `json:"contacts"`
	Groups       []directGroup   `json:"groups"`
	Blocked      []string        `json:"blocked"`
	Missed       []directMissed  `json:"missed"`
}

const (
	directMaxContacts = 50
	directMaxGroups   = 20
)

var (
	directServer  = envOr("PU2PNY_DIRECT_SERVER", "xlx026.net:43070")
	directStoreMu sync.Mutex
	directOnline  = map[string]directContact{}
	direct        directApp
	directHeld    atomic.Bool // the radio is in a Direct call: no gateway may start
)

func loadDirectStore() directStore {
	d := directStore{}
	_ = json.Unmarshal([]byte(readFile(setupStatePath("direct.json"))), &d)
	return d
}

func editDirectStore(f func(*directStore) error) error {
	directStoreMu.Lock()
	defer directStoreMu.Unlock()
	d := loadDirectStore()
	if err := f(&d); err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return writeSetupState("direct.json", b)
}

func (d *directStore) contact(name string) *directContact {
	for i := range d.Contacts {
		if d.Contacts[i].Callsign == name {
			return &d.Contacts[i]
		}
	}
	return nil
}

func (d *directStore) group(id string) *directGroup {
	for i := range d.Groups {
		if d.Groups[i].ID == id {
			return &d.Groups[i]
		}
	}
	return nil
}

// friendKeys are the people to whom a path is kept open without the server.
func friendKeys(n *directNode) map[string]string {
	out := map[string]string{}
	d := loadDirectStore()
	for _, g := range d.Groups {
		for x, k := range g.Keys {
			if k != "" && x != n.name {
				out[x] = k
			}
		}
	}
	for _, c := range d.Contacts {
		if c.X != "" {
			out[c.Callsign] = c.X
		}
	}
	for _, b := range d.Blocked {
		delete(out, b)
	}
	return out
}

// directApp connects the engine to this hotspot.
type directApp struct {
	radioMu sync.Mutex // one call at a time takes or gives back the radio
	owner   string
	stepMu  sync.Mutex
	mu      sync.Mutex
	node    *directNode
	err     string
	radio   *net.UDPConn
	proto   string
	before  *ProtocolProfile // what was on the air, when the call needed another mode
}

func (a *directApp) get() *directNode {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.node
}

// supervise starts and stops the engine according to the switch in the panel.
func (a *directApp) supervise() {
	for i := 0; ; i++ {
		a.step()
		if n := a.get(); n != nil && i%6 == 0 {
			n.friends(friendKeys(n))
			deliverChat(n)
		}
		time.Sleep(5 * time.Second)
	}
}

func (a *directApp) setErr(msg string) {
	a.mu.Lock()
	changed := a.err != msg
	a.err = msg
	a.mu.Unlock()
	if changed {
		broadcastEvent(map[string]any{"reason": "direct", "run_id": runID})
	}
}

func (a *directApp) step() {
	a.stepMu.Lock()
	defer a.stepMu.Unlock()
	st := loadDirectStore()
	on := st.Enabled
	c := loadConfig()
	call := strings.ToUpper(strings.TrimSpace(c.Callsign))
	n := a.get()
	if n != nil && (!on || n.base != call || n.useServer == st.NoServer) {
		n.Close()
		a.mu.Lock()
		a.node = nil
		a.err = ""
		a.mu.Unlock()
		n = nil
		if !on {
			broadcastEvent(map[string]any{"reason": "direct", "run_id": runID})
		}
	}
	if n != nil || !on || !directNameRx.MatchString(call) {
		return
	}
	if !internetUp() {
		a.setErr("sem acesso à internet no momento")
		return
	}
	if time.Now().Year() < 2025 {
		a.setErr("acertando o relógio do hotspot")
		return
	}
	keys, _, err := loadDirectKeys()
	if err == nil {
		name := call
		if saved := readTrim(setupStatePath("direct-name")); strings.HasPrefix(saved, call+"-") && directNameRx.MatchString(saved) {
			name = saved
		}
		n, err = newDirectNode(a, keys, name, map[bool]string{false: directServer}[st.NoServer], directDefaults, false)
	}
	if err != nil {
		a.setErr(err.Error())
		return
	}
	a.mu.Lock()
	a.err = ""
	a.node = n
	a.mu.Unlock()
	go n.friends(friendKeys(n))
	broadcastEvent(map[string]any{"reason": "direct", "run_id": runID})
}

func (a *directApp) Proto() string { return strings.ToUpper(loadConfig().Protocol) }

func (a *directApp) CanUse(proto string) bool {
	c := loadConfig()
	return strings.EqualFold(c.Protocol, proto) || c.Profiles[proto].RXHz > 0
}

func (a *directApp) KnownKeys(name string) (string, string) {
	d := loadDirectStore()
	if c := d.contact(name); c != nil && c.X != "" {
		return c.Ed, c.X
	}
	for _, g := range d.Groups {
		if k := g.Keys[name]; k != "" {
			return "", k
		}
	}
	return "", ""
}

func (a *directApp) Policy(from string, _ directInvite) string {
	d := loadDirectStore()
	for _, b := range d.Blocked {
		if b == from {
			return "refuse"
		}
	}
	if d.OnlyContacts && d.contact(from) == nil {
		return "refuse"
	}
	if d.Busy {
		return "busy"
	}
	// Answering alone needs the identity already known, not only the callsign.
	if c := d.contact(from); c != nil && c.X != "" && d.Auto {
		return "accept"
	}
	return "ask"
}

// TakeRadio puts the call in the place of the gateway. The mode changes if needed, and
// what was on the air comes back at the end.
func (a *directApp) TakeRadio(id, proto string, out func([]byte)) error {
	a.radioMu.Lock()
	defer a.radioMu.Unlock()
	a.release() // what a previous call may have left
	a.owner = id
	port, ok := directModes[proto]
	if !ok {
		return errors.New("este modo não funciona em chamada direta")
	}
	for i := 0; i < 300 && callActive(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	c := loadConfig()
	if !strings.EqualFold(c.Protocol, proto) {
		p, ok := c.Profiles[proto]
		if !ok || p.RXHz == 0 {
			return errors.New("configure este modo em Protocolos antes")
		}
		old := currentProfile(c)
		if err := activateProfile(p); err != nil {
			return errors.New("não foi possível trocar de modo")
		}
		a.mu.Lock()
		a.before = &old
		a.mu.Unlock()
		c = loadConfig()
	}
	if tuneActive() {
		restartRadio() // ends the guided tuning and puts the saved offset back
	}
	directHeld.Store(true)
	gw := gatewayProcessForProtocol(proto, c.NetworkKind)
	_, _ = run(5*time.Second, "killall", gw)
	var conn *net.UDPConn
	var err error
	for i := 0; i < 40; i++ {
		if conn, err = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port.gateway}); err == nil {
			break
		}
		if i == 20 {
			_, _ = run(5*time.Second, "killall", "-9", gw)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err == nil && !strings.EqualFold(loadConfig().Protocol, proto) {
		conn.Close()
		err = errors.New("o modo mudou")
	}
	if err != nil {
		a.release()
		return errors.New("não foi possível ligar o rádio na chamada")
	}
	a.mu.Lock()
	a.radio, a.proto = conn, proto
	a.mu.Unlock()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := conn.ReadFromUDP(buf)
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err == nil && from.Port == port.host && from.IP.IsLoopback() {
				out(append([]byte(nil), buf[:n]...))
			}
		}
	}()
	return nil
}

func (a *directApp) Deliver(proto string, frame []byte) {
	a.mu.Lock()
	conn := a.radio
	a.mu.Unlock()
	if conn == nil {
		return
	}
	_, _ = conn.WriteToUDP(directAdapt(proto, frame, loadConfig()), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: directModes[proto].host})
}

func (a *directApp) ReleaseRadio(id string) {
	a.radioMu.Lock()
	defer a.radioMu.Unlock()
	if a.owner == id {
		a.release()
	}
}

// abandon ends the call because the operator is changing the configuration: the mode that
// was on the air before does not come back over it.
func (a *directApp) abandon() {
	if !directHeld.Load() {
		return
	}
	a.mu.Lock()
	a.before = nil
	n := a.node
	a.mu.Unlock()
	if n != nil {
		n.Hangup()
	}
}

func (a *directApp) release() {
	a.mu.Lock()
	conn, before := a.radio, a.before
	a.radio, a.proto, a.before = nil, "", nil
	a.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
	if !directHeld.Swap(false) && before == nil {
		return
	}
	resetGatewayLinks()
	if before != nil {
		_ = activateProfile(*before)
		return
	}
	if procAlive("MMDVM-Host") {
		_, _ = run(20*time.Second, "/usr/local/sbin/pu2pny-radio", "gateways")
	}
}

func (a *directApp) Changed(event, who string) {
	switch event {
	case "registered":
		_ = writeSetupState("direct-name", []byte(who+"\n"))
	case "incoming":
		screenWake()
		directScreen("CHAMADA DIRETA", who)
	case "missed":
		_ = editDirectStore(func(d *directStore) error {
			d.Missed = append([]directMissed{{who, time.Now().UTC().Format(time.RFC3339)}}, d.Missed...)
			if len(d.Missed) > 10 {
				d.Missed = d.Missed[:10]
			}
			return nil
		})
		directScreen("PERDIDA", who)
	case "member":
		if n := a.get(); n != nil {
			n.mu.Lock()
			talk := n.session != nil && n.session.Members[who] != nil && n.session.Members[who].State == "connected"
			n.mu.Unlock()
			if talk {
				keepIdentity(n, who)
			}
		}
	case "erase":
		erasePrivate(who)
	case "erase-group":
		erasePrivate(groupConv(who))
	}
	linkChanged()
	netLogDirect(event, who)
	broadcastEvent(map[string]any{"reason": "direct", "run_id": runID})
}

// keepIdentity saves the key of a contact on the first conversation; from then on nobody
// else can use that callsign with this hotspot.
func keepIdentity(n *directNode, who string) {
	n.mu.Lock()
	p := n.peers[who]
	n.mu.Unlock()
	if d := loadDirectStore(); p == nil || d.contact(who) == nil || d.contact(who).X != "" {
		return
	}
	_ = editDirectStore(func(d *directStore) error {
		if c := d.contact(who); c != nil {
			c.Ed, c.X = p.ed, p.x
		}
		return nil
	})
}

func netLogDirect(event, who string) {
	if t := map[string]string{"registered": "disponível como", "incoming": "recebendo de", "missed": "perdida de", "refused": "recusada de", "ended": "terminou"}[event]; t != "" {
		netLog("chamada direta: %s %s", t, who)
	}
}

// directScreen writes on the idle page of a Nextion wired to the MMDVM board.
func directScreen(title, who string) {
	d := loadDisplayConfig()
	if d.Type != "nextion" || (d.Connection != "modem" && d.Port != "modem") || !nxHostOn() || callActive() {
		return
	}
	go func() {
		time.Sleep(500 * time.Millisecond) // the screen may be lighting up
		nxSend(nextionFrame(fmt.Sprintf(`t0.txt="%s"`, title)))
		nxSend(nextionFrame(fmt.Sprintf(`t1.txt="%s"`, who)))
	}()
}

// directLabel is the name of the call for the panel, empty when there is none.
func directLabel() string {
	if !directHeld.Load() {
		return ""
	}
	n := direct.get()
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.session == nil {
		return ""
	}
	if n.session.Group != "" {
		return n.session.Group
	}
	var on []string
	for x, m := range n.session.Members {
		if m.State == "connected" {
			on = append(on, x)
		}
	}
	return strings.Join(on, ", ")
}

// directLive answers whether the two hotspots are really talking.
func directLive() bool {
	n := direct.get()
	if n == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.session != nil {
		for _, m := range n.session.Members {
			if m.live && !m.weak {
				return true
			}
		}
	}
	return false
}

// callGroup is the group of the call in progress, with whoever was added to it. The guests
// are in the group only while the call lasts; nil when the call is not of a group.
func callGroup(n *directNode) *directGroup {
	n.mu.Lock()
	s := n.session
	if s == nil || s.Group == "" {
		n.mu.Unlock()
		return nil
	}
	g := directGroup{ID: s.GID, Name: s.Group, Members: []string{n.name}}
	var on []string
	for x, m := range s.Members {
		if m.State == "connected" {
			on = append(on, x)
		}
	}
	n.mu.Unlock()
	sort.Strings(on)
	d := loadDirectStore()
	if g.ID == "" { // called by a version that does not send it
		g.ID = strings.TrimPrefix(groupConv(g.Name), "#")
	}
	if saved := d.group(g.ID); saved != nil {
		g.Owner, g.Members = saved.Owner, append([]string(nil), saved.Members...)
	}
	for _, x := range on {
		if !g.has(x) {
			g.Members = append(g.Members, x)
		}
	}
	return &g
}

// groupOf finds a group by its id: the one of the call first, because it may have guests.
func groupOf(n *directNode, id string) *directGroup {
	if g := callGroup(n); g != nil && g.ID == id && id != "" {
		return g
	}
	d := loadDirectStore()
	return d.group(id)
}

// adoptGroup learns the id of the group of this call from who is in it, when the caller has
// a version that does not send the id and the group is not saved here.
func adoptGroup(n *directNode, from, id string) {
	g := callGroup(n)
	if g == nil || g.ID != "" || !g.has(from) || knownGID(id) == "" {
		return
	}
	n.mu.Lock()
	if n.session != nil && n.session.GID == "" {
		n.session.GID = id
	}
	n.mu.Unlock()
}

func groupConv(name string) string {
	if knownGID(name) != "" {
		return "#" + name
	}
	d := loadDirectStore()
	for _, g := range d.Groups {
		if g.Name == name {
			return "#" + g.ID
		}
	}
	return ""
}

func directSummary() map[string]any {
	n := direct.get()
	if n == nil {
		return map[string]any{"state": "off", "unread": chatUnread(""), "unread_groups": chatUnread("#")}
	}
	out := n.Snapshot()
	out["unread"], out["unread_groups"] = chatUnread(""), chatUnread("#")
	return out
}

// checkContacts asks the server who is available, while somebody looks at the page.
func checkContacts() {
	n := direct.get()
	if n == nil {
		return
	}
	for _, c := range loadDirectStore().Contacts {
		directStoreMu.Lock()
		old := directOnline[c.Callsign]
		due := time.Since(old.checked) > 10*time.Second
		if due {
			old.checked = time.Now()
			directOnline[c.Callsign] = old
		}
		directStoreMu.Unlock()
		if !due {
			continue
		}
		go func(name string) {
			online, busy, proto, call := n.fullStatus(name)
			directStoreMu.Lock()
			was := directOnline[name]
			directOnline[name] = directContact{online: online, busy: busy, proto: proto, call: call, checked: time.Now()}
			directStoreMu.Unlock()
			if was.online != online || was.busy != busy || was.proto != proto || was.call != call {
				broadcastEvent(map[string]any{"reason": "direct", "run_id": runID})
			}
		}(c.Callsign)
	}
}

func directPayload() map[string]any {
	n := direct.get()
	d, out := loadDirectStore(), directSummary()
	contacts, mine := []map[string]any{}, ""
	if n != nil {
		mine = n.callKind()
	}
	directStoreMu.Lock()
	for i, c := range d.Contacts {
		row := map[string]any{"callsign": c.Callsign, "name": c.Name, "known": c.X != "", "n": i + 1}
		with := n != nil && n.inCall(c.Callsign) != nil
		row["online"] = n != nil && (directOnline[c.Callsign].online || with)
		if row["online"] == true { // being in a conversation is told apart from being busy
			row["call"] = directOnline[c.Callsign].call
			if with {
				row["call"] = mine
			}
		}
		row["busy"] = row["online"] == true && directOnline[c.Callsign].busy && row["call"] == ""
		if row["online"] == true {
			row["protocol"] = directOnline[c.Callsign].proto
		}
		if p := peekOperator(strings.SplitN(c.Callsign, "-", 2)[0]); p != nil {
			row["photo_url"], row["country_code"], row["city"] = p.PhotoURL, p.CountryCode, p.City
		}
		if p := peekOperator(strings.SplitN(c.Callsign, "-", 2)[0]); p != nil && c.Name == "" {
			row["name"] = p.Name
		}
		contacts = append(contacts, row)
	}
	directStoreMu.Unlock()
	direct.mu.Lock()
	errText := direct.err
	direct.mu.Unlock()
	proto := strings.ToUpper(loadConfig().Protocol)
	_, can := directModes[proto]
	groups := make([]directGroup, len(d.Groups))
	copy(groups, d.Groups)
	for i := range groups {
		groups[i].Keys = nil
	}
	if n != nil {
		if g := callGroup(n); g != nil && g.ID != "" {
			out["group_id"] = g.ID
			if d.group(g.ID) == nil { // added to a group that is not saved here
				groups = append(groups, *g)
				out["guest"] = true
			}
		}
	}
	blocked := make([]string, len(d.Blocked))
	copy(blocked, d.Blocked)
	missed := make([]directMissed, len(d.Missed))
	copy(missed, d.Missed)
	out["ok"], out["enabled"], out["auto"], out["error"] = true, d.Enabled, d.Auto, errText
	out["contacts"], out["groups"], out["blocked"], out["missed"] = contacts, groups, blocked, missed
	if n == nil { // still starting: the page needs the name from the first moment
		out["name"], out["available"] = strings.ToUpper(strings.TrimSpace(loadConfig().Callsign)), false
	}
	if n != nil {
		out["code"] = directCode(n.name, n.keys)
	}
	out["presence"] = map[bool]string{true: "on", false: "off"}[d.Enabled]
	if d.Enabled && d.Busy {
		out["presence"] = "busy"
	}
	out["only"] = d.OnlyContacts
	out["no_server"], out["board"] = d.NoServer, raspberryModel()
	out["max_file"] = fileMax
	out["max_people"], out["current_protocol"], out["can_call"] = directMaxPeople, proto, can
	return out
}

func directHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET", http.StatusMethodNotAllowed)
		return
	}
	checkContacts()
	writeJSON(w, 200, directPayload())
}

func directActionHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !requireOrigin(w, r) {
		return
	}
	var in struct {
		Action   string   `json:"action"`
		Callsign string   `json:"callsign"`
		Name     string   `json:"name"`
		Members  []string `json:"members"`
		On       bool     `json:"on"`
		ID       string   `json:"id"`
		Text     string   `json:"text"`
	}
	fail := func(code int, msg string) { writeJSON(w, code, map[string]any{"ok": false, "error": msg}) }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		fail(400, "pedido inválido")
		return
	}
	call := strings.ToUpper(strings.TrimSpace(in.Callsign))
	name := []rune(strings.TrimSpace(in.Name))
	if len(name) > 24 {
		name = name[:24]
	}
	needCall := map[string]bool{"call": true, "add": true, "remove": true, "block": true, "unblock": true, "invite": true}[in.Action]
	if needCall && !directNameRx.MatchString(call) {
		fail(400, "indicativo inválido")
		return
	}
	n := direct.get()
	if n == nil && map[string]bool{"call": true, "group-call": true, "answer": true, "refuse": true, "send": true, "group-save": true, "invite": true}[in.Action] {
		fail(409, "ligue antes a opção Disponível")
		return
	}
	var err error
	msg := "Salvo."
	switch in.Action {
	case "enable":
		if in.On && !directNameRx.MatchString(strings.ToUpper(loadConfig().Callsign)) {
			fail(409, "salve antes o seu indicativo em Protocolos")
			return
		}
		err = editDirectStore(func(d *directStore) error { d.Enabled, d.Busy = in.On, false; return nil })
		if err == nil {
			broadcastEvent(map[string]any{"reason": "direct", "run_id": runID})
			goAside(direct.step)
		}
		msg = map[bool]string{true: "Você está disponível para chamadas.", false: "Chamadas desligadas."}[in.On]
	case "busy": // available for messages, but the calls do not ring
		if !directNameRx.MatchString(strings.ToUpper(loadConfig().Callsign)) {
			fail(409, "salve antes o seu indicativo em Protocolos")
			return
		}
		err = editDirectStore(func(d *directStore) error { d.Enabled, d.Busy = true, true; return nil })
		if err == nil {
			broadcastEvent(map[string]any{"reason": "direct", "run_id": runID})
			goAside(direct.step)
		}
		msg = "Você aparece como ocupado. As chamadas não tocam."
	case "clear-last":
		if n != nil {
			n.mu.Lock()
			n.last = ""
			n.mu.Unlock()
		}
	case "auto":
		err = editDirectStore(func(d *directStore) error { d.Auto = in.On; return nil })
	case "only":
		err = editDirectStore(func(d *directStore) error { d.OnlyContacts = in.On; return nil })
	case "call":
		err, msg = n.Call([]string{call}, ""), "Chamando "+call+"."
	case "group-call":
		d := loadDirectStore()
		err = errors.New("grupo não encontrado")
		if g := d.group(in.ID); g != nil {
			err, msg = n.Call(g.Members, g.Name, g.ID), "Chamando o grupo "+g.Name+"."
		}
	case "invite":
		err, msg = n.Invite(call), "Chamando "+call+" para o grupo."
	case "answer":
		go func() { _ = n.Answer(true) }()
		msg = "Atendendo."
	case "refuse":
		err, msg = n.Answer(false), "Chamada recusada."
	case "hangup":
		if n != nil {
			over := make(chan struct{})
			go func() { n.Hangup(); close(over) }()
			select {
			case <-over:
			case <-time.After(1500 * time.Millisecond): // the radio comes back aside
			}
		}
		msg = "Chamada encerrada. Voltando ao que estava antes."
	case "add":
		err, msg = editDirectStore(func(d *directStore) error {
			if c := d.contact(call); c != nil {
				c.Name = string(name)
				return nil
			}
			if len(d.Contacts) >= directMaxContacts {
				return errors.New("a lista de contatos está cheia")
			}
			d.Contacts = append(d.Contacts, directContact{Callsign: call, Name: string(name)})
			return nil
		}), call+" está nos seus contatos."
	case "remove":
		err, msg = editDirectStore(func(d *directStore) error {
			keep := []directContact{}
			for _, c := range d.Contacts {
				if c.Callsign != call {
					keep = append(keep, c)
				}
			}
			d.Contacts = keep
			return nil
		}), call+" saiu dos contatos."
	case "block":
		if n != nil {
			n.mu.Lock()
			ringing := n.incoming != nil && n.incoming.from == call
			n.mu.Unlock()
			if ringing {
				_ = n.Answer(false)
			}
		}
		err, msg = editDirectStore(func(d *directStore) error {
			for _, b := range d.Blocked {
				if b == call {
					return nil
				}
			}
			d.Blocked = append(d.Blocked, call)
			return nil
		}), call+" não pode mais chamar você."
	case "unblock":
		err, msg = editDirectStore(func(d *directStore) error {
			keep := []string{}
			for _, b := range d.Blocked {
				if b != call {
					keep = append(keep, b)
				}
			}
			d.Blocked = keep
			return nil
		}), call+" pode chamar você de novo."
	case "group-save":
		n.mu.Lock()
		me := n.name
		n.mu.Unlock()
		members, seen := []string{me}, map[string]bool{me: true}
		for _, m := range in.Members {
			if m = strings.ToUpper(strings.TrimSpace(m)); m == "" || seen[m] {
				continue
			}
			if !directNameRx.MatchString(m) {
				fail(400, m+" não é um indicativo válido")
				return
			}
			seen[m] = true
			members = append(members, m)
		}
		if len(name) == 0 || len(members) < 2 {
			fail(400, "informe o nome e pelo menos um indicativo")
			return
		}
		if len(members) > directMaxPeople {
			fail(400, fmt.Sprintf("são no máximo %d pessoas, contando você", directMaxPeople))
			return
		}
		err, msg = editDirectStore(func(d *directStore) error {
			g := directGroup{ID: newChatID(), Name: string(name), Owner: me, Members: members, Keys: map[string]string{me: n.keys.xPub()}}
			for _, x := range members {
				if c := d.contact(x); c != nil && c.X != "" {
					g.Keys[x] = c.X
				} else if x != me && d.NoServer {
					return errors.New("sem servidor, adicione antes " + x + " pelo código")
				}
			}
			if old := d.group(in.ID); old != nil {
				if old.Owner != me {
					return errors.New("só " + old.Owner + " pode mudar este grupo")
				}
				g.ID = old.ID
				*old = g
				return nil
			}
			if len(d.Groups) >= directMaxGroups {
				return errors.New("a lista de grupos está cheia")
			}
			d.Groups = append(d.Groups, g)
			return nil
		}), "Grupo "+string(name)+" salvo."
	case "group-delete":
		err, msg = editDirectStore(func(d *directStore) error {
			keep := []directGroup{}
			for _, g := range d.Groups {
				if g.ID != in.ID {
					keep = append(keep, g)
				}
			}
			d.Groups = keep
			return nil
		}), "Grupo apagado deste hotspot."
		erasePrivate("#" + in.ID)
	case "add-code":
		who, x, e := parseDirectCode(in.Text)
		if e != nil {
			fail(400, e.Error())
			return
		}
		if n != nil && n.keys.xPub() == x {
			fail(400, "este é o seu próprio código; peça o da outra pessoa")
			return
		}
		err, msg = editDirectStore(func(d *directStore) error {
			if c := d.contact(who); c != nil {
				if c.X != "" && c.X != x {
					return errors.New(who + " já está salvo com outra identidade; confirme com a pessoa, apague o contato e adicione de novo")
				}
				c.X = x
				return nil
			}
			if len(d.Contacts) >= directMaxContacts {
				return errors.New("a lista de contatos está cheia")
			}
			d.Contacts = append(d.Contacts, directContact{Callsign: who, Name: string(name), X: x})
			return nil
		}), who+" está nos seus contatos. Ele também precisa colar o seu código."
		if n != nil && err == nil {
			go n.friends(friendKeys(n))
		}
	case "server":
		err = editDirectStore(func(d *directStore) error { d.NoServer = !in.On; return nil })
		goAside(direct.step)
		msg = map[bool]string{true: "Usando o servidor XLX026 para encontrar as estações.", false: "Sem servidor: só com quem trocou código com você."}[in.On]
	case "suffix":
		base := strings.ToUpper(loadConfig().Callsign)
		if in.Text != "" && (len(in.Text) != 1 || in.Text[0] < '1' || in.Text[0] > '9') {
			fail(400, "escolha de 1 a 9")
			return
		}
		if in.Text != "" {
			base += "-" + in.Text
		}
		err = writeSetupState("direct-name", []byte(base+"\n"))
		if n != nil {
			n.Close()
			direct.mu.Lock()
			direct.node = nil
			direct.mu.Unlock()
		}
		goAside(direct.step)
	case "send":
		err, msg = sendChat(n, in.ID, in.Text), "Enviada."
	case "read":
		markChatRead(n, in.ID)
	case "delete-chat":
		erasePrivate(in.ID)
		msg = "Conversa apagada deste hotspot."
	case "clear-missed":
		err = editDirectStore(func(d *directStore) error { d.Missed = nil; return nil })
	default:
		fail(400, "ação inválida")
		return
	}
	if err != nil {
		fail(409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message": msg, "direct": directPayload()})
}

func directChatHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, 200, chatSnapshot(r.URL.Query().Get("c")))
}
