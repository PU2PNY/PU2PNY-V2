package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Text conversations between hotspots, private or in a group. They live only in the memory:
// they end with the private call or when the hotspot restarts. Each message goes sealed to
// each person, by the same paths of the voice, and waits here while the other is away.

const (
	chatMaxText  = 400 // characters
	chatKeep     = 100 // messages per conversation
	chatMaxConvs = 60
	chatMaxAge   = 7 * 24 * time.Hour // of a message that could not be delivered
)

type chatMessage struct {
	ID    string            `json:"id"`
	From  string            `json:"from"`
	Text  string            `json:"text"`
	At    string            `json:"at"`
	Mine  bool              `json:"mine,omitempty"`
	State map[string]string `json:"state,omitempty"` // for each recipient: wait, ok, read, late or fail
	File  *chatFile         `json:"file,omitempty"`

	seen map[string]bool // mine: who opened it before the file was complete
	told bool            // from others: the sender already knows that it was seen
}

type chatConv struct {
	ID       string        `json:"id"` // callsign, or # and the id of the group
	Unread   int           `json:"unread,omitempty"`
	Messages []chatMessage `json:"messages"`
}

type chatWire struct {
	ID    string `json:"id"`
	Group string `json:"g,omitempty"`
	Text  string `json:"t"`
	TS    int64  `json:"ts"`
}

type chatBox struct {
	mu    sync.Mutex
	ready bool
	convs map[string]*chatConv
	busy  map[string]bool
	rate  map[string][]time.Time
}

var chat chatBox

func newChatID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (b *chatBox) loadLocked() {
	if b.ready {
		return
	}
	b.ready, b.convs, b.busy, b.rate = true, map[string]*chatConv{}, map[string]bool{}, map[string][]time.Time{}
	// The conversation is never kept: up to R29 it was written here.
	_ = os.Remove(setupStatePath("direct-chat.json"))
}

// erasePrivate forgets the messages and the files of a conversation.
func erasePrivate(conv string) {
	if conv == "" {
		return
	}
	deleteChat(conv)
	dropFiles(conv)
}

func (b *chatBox) addLocked(conv string, m chatMessage) bool {
	b.loadLocked()
	c := b.convs[conv]
	if c == nil {
		if len(b.convs) >= chatMaxConvs {
			return false
		}
		c = &chatConv{ID: conv}
		b.convs[conv] = c
	}
	for _, x := range c.Messages {
		if x.ID == m.ID && x.From == m.From {
			return true // the confirmation got lost and it came again
		}
	}
	c.Messages = append(c.Messages, m)
	if len(c.Messages) > chatKeep {
		c.Messages = append([]chatMessage(nil), c.Messages[len(c.Messages)-chatKeep:]...)
	}
	if !m.Mine {
		c.Unread++
	}
	return true
}

func cleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if (r < ' ' && r != '\n') || r == 0x7f || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return -1 // controls, and the ones that write backwards
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return strings.TrimSpace(s)
}

// sendChat keeps the message and starts the delivery.
func sendChat(n *directNode, conv, text string) error {
	text = cleanText(text)
	if text == "" {
		return errors.New("escreva a mensagem")
	}
	if utf8.RuneCountInString(text) > chatMaxText || len(text) > 1000 {
		return fmt.Errorf("a mensagem pode ter até %d letras", chatMaxText)
	}
	n.mu.Lock()
	me := n.name
	n.mu.Unlock()
	to := []string{conv}
	if strings.HasPrefix(conv, "#") {
		g := groupOf(n, conv[1:])
		if g == nil {
			return errors.New("grupo não encontrado")
		}
		to = nil
		for _, x := range g.Members {
			if x != me {
				to = append(to, x)
			}
		}
	} else if !directNameRx.MatchString(conv) || conv == me {
		return errors.New("indicativo inválido")
	}
	m := chatMessage{ID: newChatID(), From: me, Text: text, At: time.Now().UTC().Format(time.RFC3339), Mine: true, State: map[string]string{}}
	for _, x := range to {
		m.State[x] = "wait"
	}
	chat.mu.Lock()
	ok := chat.addLocked(conv, m)
	chat.mu.Unlock()
	if !ok {
		return errors.New("há conversas demais; apague uma")
	}
	goAside(func() { deliverChat(n) })
	return nil
}

type chatPending struct {
	conv string
	msg  chatMessage
}

// deliverChat tries everything that is waiting, one conversation path per person.
func deliverChat(n *directNode) {
	chat.mu.Lock()
	chat.loadLocked()
	by := map[string][]chatPending{}
	for _, c := range chat.convs {
		for i := range c.Messages {
			m := &c.Messages[i]
			if m.File != nil {
				continue // goes by its own way
			}
			at, _ := time.Parse(time.RFC3339, m.At)
			for who, st := range m.State {
				if st != "wait" {
					continue
				}
				if time.Since(at) > chatMaxAge {
					m.State[who] = "late"
					continue
				}
				if !chat.busy[who] {
					by[who] = append(by[who], chatPending{c.ID, *m})
				}
			}
		}
	}
	for who := range by {
		chat.busy[who] = true
	}
	chat.mu.Unlock()
	for who, l := range by {
		go func(who string, l []chatPending) {
			defer func() { chat.mu.Lock(); delete(chat.busy, who); chat.mu.Unlock() }()
			p, err := n.quick(who)
			if err != nil {
				return
			}
			keepIdentity(n, who)
			sort.Slice(l, func(i, j int) bool { return l[i].msg.At < l[j].msg.At })
			told := map[string]bool{}
			for _, x := range l {
				w := chatWire{ID: x.msg.ID, Text: x.msg.Text}
				at, _ := time.Parse(time.RFC3339, x.msg.At)
				w.TS = at.Unix()
				var group []byte
				if strings.HasPrefix(x.conv, "#") {
					w.Group = x.conv[1:]
					if groupOf(n, w.Group) == nil {
						continue
					}
					d := loadDirectStore() // a guest does not receive the group itself
					if g := d.group(w.Group); g != nil && g.has(who) && !told[w.Group] {
						told[w.Group] = true
						group, _ = json.Marshal(g)
					}
				}
				b, _ := json.Marshal(w)
				for try := 0; try < 3 && !n.stopped(); try++ {
					if group != nil {
						n.send(p, dkGroup, group)
						time.Sleep(20 * time.Millisecond)
					}
					n.send(p, dkText, b)
					if waitChatAck(x.conv, x.msg.ID, who, n.times.relay/2) {
						break
					}
				}
			}
		}(who, l)
	}
}

func waitChatAck(conv, id, who string, wait time.Duration) bool {
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if chatState(conv, id, who) != "wait" {
			return true
		}
	}
	return false
}

func chatState(conv, id, who string) string {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if c := chat.convs[conv]; c != nil {
		for _, m := range c.Messages {
			if m.ID == id && m.Mine {
				return m.State[who]
			}
		}
	}
	return ""
}

// Message receives the text side of the conversation from the engine. The sender is already
// proven by the encryption.
func (a *directApp) Message(from string, kind byte, body []byte) {
	n := a.get()
	if n == nil {
		return
	}
	d := loadDirectStore()
	for _, x := range d.Blocked {
		if x == from {
			return
		}
	}
	switch kind {
	case dkTextAck:
		id := string(body)
		chat.mu.Lock()
		chat.loadLocked()
		for _, c := range chat.convs {
			for i := range c.Messages {
				if m := &c.Messages[i]; m.Mine && m.ID == id && m.State[from] == "wait" {
					m.State[from] = "ok"
				}
			}
		}
		chat.mu.Unlock()
	case dkRead:
		var ids []string
		if json.Unmarshal(body, &ids) != nil || len(ids) > readBatch || !chatWasRead(from, ids) {
			return
		}
	case dkFile:
		onFileOffer(n, from, body)
		return
	case dkFileData:
		onFileData(n, from, body)
		return
	case dkGroup:
		var g directGroup
		if json.Unmarshal(body, &g) != nil || !receiveGroup(n, from, g) {
			return
		}
	case dkText:
		var w chatWire
		if json.Unmarshal(body, &w) != nil || len(w.ID) != 16 {
			return
		}
		w.Text = cleanText(w.Text)
		if w.Text == "" || utf8.RuneCountInString(w.Text) > chatMaxText {
			return
		}
		if d.OnlyContacts && d.contact(from) == nil && w.Group == "" {
			return
		}
		conv := from
		if w.Group != "" {
			adoptGroup(n, from, w.Group)
			g := groupOf(n, w.Group)
			if g == nil || !g.has(from) {
				return // it will send the group again
			}
			conv = "#" + g.ID
		}
		at := time.Unix(w.TS, 0)
		if at.After(time.Now().Add(2*time.Minute)) || time.Since(at) > 2*chatMaxAge {
			at = time.Now()
		}
		chat.mu.Lock()
		chat.loadLocked()
		// At most 30 messages a minute from each person.
		r := chat.rate[from]
		for len(r) > 0 && time.Since(r[0]) > time.Minute {
			r = r[1:]
		}
		ok := len(r) < 30
		if ok {
			chat.rate[from] = append(r, time.Now())
			ok = chat.addLocked(conv, chatMessage{ID: w.ID, From: from, Text: w.Text, At: at.UTC().Format(time.RFC3339)})
		}
		chat.mu.Unlock()
		if !ok {
			return
		}
		n.mu.Lock()
		p := n.peers[from]
		n.mu.Unlock()
		if p != nil {
			n.send(p, dkTextAck, []byte(w.ID))
		}
		keepIdentity(n, from)
		screenWake()
		directScreen("MENSAGEM DE", from)
	}
	broadcastEvent(map[string]any{"reason": "chat", "run_id": runID})
}

// receiveGroup accepts a new group from a contact, and changes only from its owner.
func receiveGroup(n *directNode, from string, g directGroup) bool {
	n.mu.Lock()
	me := n.name
	n.mu.Unlock()
	name := []rune(cleanText(g.Name))
	if len(g.ID) != 16 || len(name) == 0 || len(name) > 24 || len(g.Members) < 2 || len(g.Members) > directMaxPeople || !g.has(from) || !g.has(me) || !g.has(g.Owner) {
		return false
	}
	for _, x := range g.Members {
		if !directNameRx.MatchString(x) {
			return false
		}
	}
	g.Name = string(name)
	for x := range g.Keys {
		if !g.has(x) {
			delete(g.Keys, x)
		}
	}
	changed := false
	_ = editDirectStore(func(d *directStore) error {
		old := d.group(g.ID)
		switch {
		case old == nil:
			known := d.contact(from) != nil
			if !known || len(d.Groups) >= directMaxGroups {
				return errors.New("grupo de quem não é contato")
			}
			d.Groups = append(d.Groups, g)
		case from != old.Owner || g.Owner != old.Owner || marshalCompact(old) == marshalCompact(g):
			return errors.New("sem mudança")
		default:
			*old = g
		}
		changed = true
		return nil
	})
	if changed {
		n.friends(friendKeys(n))
	}
	return changed
}

// chatSnapshot lists the conversations, the most recent first.
func chatSnapshot(open string) map[string]any {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	chat.loadLocked()
	list := []map[string]any{}
	unread := 0
	for _, c := range chat.convs {
		row := map[string]any{"id": c.ID, "unread": c.Unread}
		unread += c.Unread
		if k := len(c.Messages); k > 0 {
			m := c.Messages[k-1]
			row["at"], row["from"], row["text"], row["mine"] = m.At, m.From, m.Text, m.Mine
			if m.File != nil {
				row["text"] = "📎 " + m.File.Name
			}
		} else {
			row["at"] = ""
		}
		list = append(list, row)
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["at"].(string) > list[j]["at"].(string) })
	out := map[string]any{"ok": true, "conversations": list, "unread": unread, "max_text": chatMaxText, "messages": []chatMessage{}}
	if c := chat.convs[open]; c != nil {
		// The states change while the answer is written: copy them.
		b, _ := json.Marshal(c.Messages)
		out["messages"], out["files"] = json.RawMessage(b), filesOf(open)
	}
	return out
}

const readBatch = 40 // ids in one packet

var readRetry = []time.Duration{0, 1500 * time.Millisecond, 5 * time.Second}

// markChatRead is called when the conversation is open on the screen. Who wrote is told.
func markChatRead(n *directNode, conv string) {
	chat.mu.Lock()
	chat.loadLocked()
	by := map[string][]string{}
	if c := chat.convs[conv]; c != nil {
		c.Unread = 0
		for i := range c.Messages {
			if m := &c.Messages[i]; !m.Mine && !m.told {
				m.told = true
				by[m.From] = append(by[m.From], m.ID)
			}
		}
	}
	chat.mu.Unlock()
	if n == nil {
		return
	}
	for who, ids := range by {
		go tellRead(n, conv, who, ids)
	}
}

// tellRead repeats the notice, because it has no confirmation: receiving it twice changes nothing.
func tellRead(n *directNode, conv, who string, ids []string) {
	for _, d := range loadDirectStore().Blocked {
		if d == who {
			return
		}
	}
	p, err := n.quick(who)
	if err != nil {
		chat.mu.Lock()
		if c := chat.convs[conv]; c != nil {
			for i := range c.Messages {
				for _, id := range ids {
					if m := &c.Messages[i]; m.From == who && m.ID == id {
						m.told = false // goes with the next one
					}
				}
			}
		}
		chat.mu.Unlock()
		return
	}
	for _, d := range readRetry {
		time.Sleep(d)
		if n.stopped() {
			return
		}
		for l := ids; len(l) > 0; {
			k := min(len(l), readBatch)
			b, _ := json.Marshal(l[:k])
			n.send(p, dkRead, b)
			l = l[k:]
		}
	}
}

// chatWasRead accepts the notice only from who received the message.
func chatWasRead(from string, ids []string) bool {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	chat.loadLocked()
	changed := false
	for _, c := range chat.convs {
		for i := range c.Messages {
			m := &c.Messages[i]
			st, sent := m.State[from]
			if !m.Mine || !sent || st == "read" || !slices.Contains(ids, m.ID) {
				continue
			}
			if m.File != nil && st != "ok" {
				if m.seen == nil {
					m.seen = map[string]bool{}
				}
				m.seen[from] = true
				continue
			}
			m.State[from], changed = "read", true
		}
	}
	return changed
}

func deleteChat(conv string) {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	chat.loadLocked()
	delete(chat.convs, conv)
}

// chatUnread counts what was not read yet, in the conversations that begin with the prefix.
func chatUnread(prefix string) int {
	chat.mu.Lock()
	defer chat.mu.Unlock()
	chat.loadLocked()
	n := 0
	for _, c := range chat.convs {
		if strings.HasPrefix(c.ID, prefix) {
			n += c.Unread
		}
	}
	return n
}
