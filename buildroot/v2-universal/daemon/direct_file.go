package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Files inside a private call. They go sealed from one hotspot to the other, stay only in
// memory, and whoever receives them saves them on the own computer or phone, by the
// browser. When the call ends everything is forgotten.

const (
	fileMax      = 8 << 20  // direct path between the hotspots
	fileMaxRelay = 1 << 20  // through the server, which is shared by everybody
	fileHold     = 32 << 20 // of all the files together, for the memory of a Pi Zero
	fileMaxOpen  = 24
	fileChunk    = 1000
	fileBurst    = 32
	fileStall    = 20 * time.Second
	fileFirst    = 8 * time.Second // older versions never answer
)

type chatFile struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int    `json:"size"`
}

type fileOffer struct {
	ID    string `json:"id"`
	SID   string `json:"sid"`
	Name  string `json:"n"`
	Type  string `json:"m"`
	Size  int    `json:"s"`
	Sum   string `json:"h"`
	Group string `json:"g,omitempty"`
}

type fileAck struct {
	ID   string `json:"id"`
	Miss []int  `json:"miss,omitempty"` // the first ones that are missing
	Left int    `json:"left"`
	Done bool   `json:"done,omitempty"`
	Why  string `json:"why,omitempty"` // refused
}

type directFile struct {
	offer fileOffer
	conv  string
	from  string
	mine  bool
	data  []byte
	got   []bool
	left  int
	ready bool
	sent  map[string]int // percentage for each recipient
	told  int
}

var (
	filesMu  sync.Mutex
	files    = map[string]*directFile{}
	fileIDRx = regexp.MustCompile(`^[0-9a-f]{16}$`)
	filePace = 8 * time.Millisecond
)

func fileKey(from, id string) string { return from + "/" + id }     // received
func sentKey(me, id string) string   { return ">" + me + "/" + id } // sent from here

func dropFiles(conv string) {
	filesMu.Lock()
	defer filesMu.Unlock()
	for k, f := range files {
		if f.conv == conv {
			delete(files, k)
		}
	}
}

func fileAlive(key string) bool {
	filesMu.Lock()
	defer filesMu.Unlock()
	return files[key] != nil
}

// roomLocked says whether one more file fits in memory.
func roomLocked(size int) bool {
	total := size
	for _, f := range files {
		total += len(f.data)
	}
	return total <= fileHold && len(files) < fileMaxOpen
}

func filesOf(conv string) map[string]any {
	filesMu.Lock()
	defer filesMu.Unlock()
	out := map[string]any{}
	for _, f := range files {
		if f.conv != conv {
			continue
		}
		pct := 100
		if f.mine {
			for _, p := range f.sent {
				pct = minInt(pct, p)
			}
		} else if len(f.got) > 0 {
			pct = (len(f.got) - f.left) * 100 / len(f.got)
		}
		out[fileKey(f.from, f.offer.ID)] = map[string]any{"ready": f.ready, "pct": pct}
	}
	return out
}

func cleanFileName(s string) string {
	s = path.Base(strings.ReplaceAll(cleanText(s), "\\", "/"))
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune("\n<>:\"/|?*", r) {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimLeft(s, ". ")
	if r := []rune(s); len(r) > 80 { // keep the extension
		ext := []rune(path.Ext(s))
		if len(ext) > 10 {
			ext = nil
		}
		s = string(r[:80-len(ext)]) + string(ext)
	}
	if s == "" {
		return "arquivo"
	}
	return s
}

// safeFileType lets the browser show only what cannot run anything.
func safeFileType(t string) string {
	t, _, _ = mime.ParseMediaType(t)
	switch t {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "audio/mpeg", "audio/ogg", "audio/mp4", "audio/wav", "video/mp4", "video/webm", "application/pdf":
		return t
	}
	return "application/octet-stream"
}

// inCall returns the call where this person is really connected.
func (n *directNode) inCall(who string) *directSession {
	n.mu.Lock()
	defer n.mu.Unlock()
	if s := n.session; s != nil && s.Members[who] != nil && s.Members[who].live {
		return s
	}
	return nil
}

// recipients are the people of a conversation who are in the call now.
func (n *directNode) recipients(conv string) (string, []string) {
	if !strings.HasPrefix(conv, "#") {
		if s := n.inCall(conv); s != nil && s.Group == "" {
			return s.ID, []string{conv}
		}
		return "", nil
	}
	g := callGroup(n)
	if g == nil || g.ID != conv[1:] {
		return "", nil
	}
	sid, to := "", []string{}
	for _, x := range g.Members {
		if s := n.inCall(x); s != nil {
			sid, to = s.ID, append(to, x)
		}
	}
	return sid, to
}

func (n *directNode) onFileAck(from string, body []byte) {
	var a fileAck
	if json.Unmarshal(body, &a) != nil {
		return
	}
	n.mu.Lock()
	ch := n.files[from+"/"+a.ID]
	n.mu.Unlock()
	if ch == nil {
		return
	}
	select { // only the most recent one matters
	case <-ch:
	default:
	}
	select {
	case ch <- a:
	default:
	}
}

// talking says whether there is voice now: the file waits, so the conversation is clean.
func (n *directNode) talking() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := n.session
	return time.Since(n.voiceAt) < 700*time.Millisecond || (s != nil && s.Talking != "" && time.Since(s.talkAt) < directFloor)
}

func (n *directNode) relayed(p *directPeer) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return p.addr == nil
}

// sendFile keeps the file in memory and starts sending it to who is in the call.
func sendFile(n *directNode, conv, name, kind string, data []byte) error {
	sid, to := n.recipients(conv)
	if len(to) == 0 {
		return errors.New("os anexos funcionam durante a chamada privada; ligue primeiro")
	}
	if len(data) == 0 {
		return errors.New("o arquivo está vazio")
	}
	if len(data) > fileMax {
		return fmt.Errorf("o arquivo pode ter até %d MB", fileMax>>20)
	}
	peers, big := map[string]*directPeer{}, []string{}
	for _, x := range to {
		n.mu.Lock()
		p := n.peers[x]
		n.mu.Unlock()
		if p == nil {
			continue
		}
		if len(data) > fileMaxRelay && n.relayed(p) {
			big = append(big, x) // the others still receive it
			continue
		}
		peers[x] = p
	}
	if len(peers) == 0 && len(big) > 0 {
		return fmt.Errorf("a operadora bloqueou o caminho direto até %s; assim o arquivo pode ter até %d MB", strings.Join(big, ", "), fileMaxRelay>>20)
	}
	n.mu.Lock()
	me := n.name
	n.mu.Unlock()
	sum := sha256.Sum256(data)
	o := fileOffer{ID: newChatID(), SID: sid, Name: cleanFileName(name), Type: safeFileType(kind), Size: len(data), Sum: hex.EncodeToString(sum[:])}
	if strings.HasPrefix(conv, "#") {
		o.Group = conv[1:]
	}
	f := &directFile{offer: o, conv: conv, from: me, mine: true, data: data, ready: true, sent: map[string]int{}}
	m := chatMessage{ID: o.ID, From: me, At: time.Now().UTC().Format(time.RFC3339), Mine: true, State: map[string]string{}, File: &chatFile{o.Name, o.Type, o.Size}}
	for x := range peers {
		f.sent[x], m.State[x] = 0, "wait"
	}
	for _, x := range big {
		m.State[x] = "big"
	}
	filesMu.Lock()
	ok := roomLocked(len(data))
	if ok {
		files[sentKey(me, o.ID)] = f
	}
	filesMu.Unlock()
	if !ok {
		return errors.New("há arquivos demais nesta chamada; encerre e ligue de novo para liberar espaço")
	}
	chat.mu.Lock()
	ok = chat.addLocked(conv, m)
	chat.mu.Unlock()
	if !ok {
		dropFiles(conv)
		return errors.New("há conversas demais; apague uma")
	}
	var group []byte // who never received the group would refuse the file
	d := loadDirectStore()
	g := d.group(o.Group)
	if g != nil {
		group, _ = json.Marshal(g)
	}
	for x, p := range peers {
		if g != nil && g.has(x) {
			n.send(p, dkGroup, group)
		}
		go func(x string, p *directPeer) {
			state := "fail"
			if n.push(p, x, f) {
				state = "ok"
			}
			chat.mu.Lock()
			if c := chat.convs[conv]; c != nil {
				for i := range c.Messages {
					if q := &c.Messages[i]; q.Mine && q.ID == o.ID {
						if q.State[x] = state; state == "ok" && q.seen[x] {
							q.State[x] = "read" // opened while it was still arriving
						}
					}
				}
			}
			chat.mu.Unlock()
			tellChat()
		}(x, p)
	}
	tellChat()
	return nil
}

func tellChat() { broadcastEvent(map[string]any{"reason": "chat", "run_id": runID}) }

// push sends what the other side says it is missing, until nothing is.
func (n *directNode) push(p *directPeer, who string, f *directFile) bool {
	id, key := f.offer.ID, sentKey(f.from, f.offer.ID)
	ch := make(chan fileAck, 1)
	n.mu.Lock()
	n.files[who+"/"+id] = ch
	n.mu.Unlock()
	defer func() { n.mu.Lock(); delete(n.files, who+"/"+id); n.mu.Unlock() }()
	offer, _ := json.Marshal(f.offer)
	bid, _ := hex.DecodeString(id)
	total := (len(f.data) + fileChunk - 1) / fileChunk
	best, moved, answered := total+1, time.Now(), false
	ask := true
	for !n.stopped() && fileAlive(key) && n.inCall(who) != nil {
		if ask {
			n.send(p, dkFile, offer)
		}
		var a fileAck
		select {
		case a = <-ch:
		case <-time.After(700 * time.Millisecond):
			limit := fileStall
			if !answered {
				limit = fileFirst
			}
			if n.talking() {
				moved = time.Now()
			} else if time.Since(moved) > limit {
				return false
			}
			ask = true
			continue
		case <-n.closed:
			return false
		}
		answered, ask = true, false
		if a.Done || a.Why != "" {
			if a.Done {
				filesMu.Lock()
				f.sent[who] = 100
				filesMu.Unlock()
			}
			return a.Done
		}
		if a.Left < best {
			best, moved = a.Left, time.Now()
			filesMu.Lock()
			f.sent[who] = (total - a.Left) * 100 / total
			told := f.sent[who]/10 != f.told
			f.told = f.sent[who] / 10
			filesMu.Unlock()
			if told {
				tellChat()
			}
		} else if time.Since(moved) > fileStall {
			return false
		}
		if len(a.Miss) > fileBurst {
			a.Miss = a.Miss[:fileBurst]
		}
		for k, i := range a.Miss {
			if i < 0 || i >= total {
				return false
			}
			for n.talking() && n.inCall(who) != nil {
				time.Sleep(100 * time.Millisecond)
				moved = time.Now()
			}
			relayed := n.relayed(p)
			if relayed && len(f.data) > fileMaxRelay {
				return false // the direct path was lost: do not load the shared server
			}
			b := make([]byte, 0, 13+fileChunk)
			b = append(b, bid...)
			b = binary.BigEndian.AppendUint32(b, uint32(i))
			last := byte(0)
			if k == len(a.Miss)-1 {
				last = 1
			}
			b = append(b, last)
			b = append(b, f.data[i*fileChunk:minInt((i+1)*fileChunk, len(f.data))]...)
			n.send(p, dkFileData, b)
			if relayed {
				time.Sleep(filePace * 3)
			} else {
				time.Sleep(filePace)
			}
		}
	}
	return false
}

func sendFileAck(n *directNode, to string, a fileAck) {
	n.mu.Lock()
	p := n.peers[to]
	n.mu.Unlock()
	if p != nil {
		b, _ := json.Marshal(a)
		n.send(p, dkFileAck, b)
	}
}

func (f *directFile) ackLocked() fileAck {
	a := fileAck{ID: f.offer.ID, Left: f.left, Done: f.ready}
	for i := 0; i < len(f.got) && len(a.Miss) < fileBurst; i++ {
		if !f.got[i] {
			a.Miss = append(a.Miss, i)
		}
	}
	return a
}

// onFileOffer accepts files only from who is in the private call with this hotspot.
func onFileOffer(n *directNode, from string, body []byte) {
	var o fileOffer
	s := n.inCall(from)
	if s == nil || json.Unmarshal(body, &o) != nil || o.SID != s.ID || !fileIDRx.MatchString(o.ID) {
		return
	}
	filesMu.Lock()
	if f := files[fileKey(from, o.ID)]; f != nil {
		a := f.ackLocked()
		filesMu.Unlock()
		sendFileAck(n, from, a)
		return
	}
	filesMu.Unlock()
	conv := from
	if s.Group != "" {
		adoptGroup(n, from, o.Group)
		g := callGroup(n)
		if g == nil || g.ID != o.Group || !g.has(from) {
			return
		}
		conv = "#" + g.ID
	}
	if o.Size < 1 || o.Size > fileMax || len(o.Sum) != 64 {
		sendFileAck(n, from, fileAck{ID: o.ID, Why: "size"})
		return
	}
	total := (o.Size + fileChunk - 1) / fileChunk
	o.Name, o.Type = cleanFileName(o.Name), safeFileType(o.Type)
	f := &directFile{offer: o, conv: conv, from: from, got: make([]bool, total), left: total}
	filesMu.Lock()
	if !roomLocked(o.Size) {
		filesMu.Unlock()
		sendFileAck(n, from, fileAck{ID: o.ID, Why: "full"})
		return
	}
	f.data = make([]byte, o.Size)
	files[fileKey(from, o.ID)] = f
	a := f.ackLocked()
	filesMu.Unlock()
	chat.mu.Lock()
	chat.addLocked(conv, chatMessage{ID: o.ID, From: from, At: time.Now().UTC().Format(time.RFC3339), File: &chatFile{o.Name, o.Type, o.Size}})
	chat.mu.Unlock()
	sendFileAck(n, from, a)
	screenWake()
	tellChat()
}

func onFileData(n *directNode, from string, body []byte) {
	if len(body) < 14 {
		return
	}
	id, i, last, part := hex.EncodeToString(body[:8]), int(binary.BigEndian.Uint32(body[8:12])), body[12] == 1, body[13:]
	filesMu.Lock()
	f := files[fileKey(from, id)]
	if f == nil || f.mine || i < 0 || i >= len(f.got) || len(part) != minInt(fileChunk, len(f.data)-i*fileChunk) {
		filesMu.Unlock()
		return
	}
	news, complete := false, false
	if !f.got[i] {
		copy(f.data[i*fileChunk:], part)
		f.got[i] = true
		f.left--
		complete = f.left == 0
		if p := (len(f.got) - f.left) * 10 / len(f.got); p != f.told {
			f.told, news = p, true
		}
	}
	a := f.ackLocked()
	filesMu.Unlock()
	if complete {
		go func() { // the sum of 8 MB takes a while on a Pi Zero
			sum := sha256.Sum256(f.data)
			filesMu.Lock()
			if hex.EncodeToString(sum[:]) == f.offer.Sum {
				f.ready = true
			} else {
				f.got, f.left = make([]bool, len(f.got)), len(f.got)
			}
			a := f.ackLocked()
			filesMu.Unlock()
			sendFileAck(n, from, a)
			tellChat()
		}()
		return
	}
	if last && a.Left > 0 {
		sendFileAck(n, from, a)
	}
	if news {
		tellChat()
	}
}

// directFileHandler: POST attaches a file to the call; GET gives it to the browser.
func directFileHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fail := func(code int, msg string) { writeJSON(w, code, map[string]any{"ok": false, "error": msg}) }
	switch r.Method {
	case http.MethodGet:
		filesMu.Lock()
		f := files[fileKey(q.Get("from"), q.Get("id"))]
		if f == nil {
			f = files[sentKey(q.Get("from"), q.Get("id"))]
		}
		if f == nil || !f.ready {
			filesMu.Unlock()
			fail(404, "este arquivo já foi apagado")
			return
		}
		data, o := f.data, f.offer
		filesMu.Unlock()
		how := "attachment"
		if q.Get("view") == "1" && strings.HasPrefix(o.Type, "image/") {
			how = "inline"
		}
		w.Header().Set("Content-Type", o.Type)
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		w.Header().Set("Content-Disposition", mime.FormatMediaType(how, map[string]string{"filename": o.Name}))
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	case http.MethodPost:
		if !requireOrigin(w, r) {
			return
		}
		n := direct.get()
		if n == nil {
			fail(409, "ligue antes a opção Disponível")
			return
		}
		if _, to := n.recipients(q.Get("c")); len(to) == 0 { // before receiving the whole file
			fail(409, "os anexos funcionam durante a chamada privada; ligue primeiro")
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, fileMax+1))
		if err != nil || len(data) > fileMax {
			fail(413, fmt.Sprintf("o arquivo pode ter até %d MB", fileMax>>20))
			return
		}
		if err := sendFile(n, q.Get("c"), q.Get("name"), r.Header.Get("Content-Type"), data); err != nil {
			fail(409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		http.Error(w, "GET or POST", http.StatusMethodNotAllowed)
	}
}
