package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

// Direct calls, part 1: identity, rendezvous messages and the encrypted packets that go
// from one hotspot to the other.
//
// The rendezvous server (server/2pny-direct-server) only knows who is available and from
// which address. The voice goes straight between the hotspots; when a carrier blocks that
// (CGNAT), the same encrypted packets pass through the server, which cannot open them.

type directKeys struct {
	Ed ed25519.PrivateKey
	X  *ecdh.PrivateKey
}

type directKeyFile struct {
	Ed string `json:"ed25519_private"`
	X  string `json:"x25519_private"`
}

func b64e(b []byte) string             { return base64.RawStdEncoding.EncodeToString(b) }
func b64d(s string) ([]byte, error)    { return base64.RawStdEncoding.DecodeString(s) }
func (k directKeys) edPub() string     { return b64e(k.Ed.Public().(ed25519.PublicKey)) }
func (k directKeys) xPub() string      { return b64e(k.X.PublicKey().Bytes()) }
func directIdentityPath() string       { return setupStatePath("direct-identity.json") }
func directID8(b []byte) (out [8]byte) { copy(out[:], b); return }

func newDirectKeys() (directKeys, error) {
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return directKeys{}, err
	}
	x, err := ecdh.X25519().GenerateKey(rand.Reader)
	return directKeys{ed, x}, err
}

// loadDirectKeys returns the identity of this hotspot, made on the first use.
func loadDirectKeys() (k directKeys, fresh bool, err error) {
	var f directKeyFile
	if b, e := os.ReadFile(directIdentityPath()); e == nil && json.Unmarshal(b, &f) == nil {
		ed, e1 := b64d(f.Ed)
		xb, e2 := b64d(f.X)
		if e1 == nil && e2 == nil && len(ed) == ed25519.PrivateKeySize {
			if x, e := ecdh.X25519().NewPrivateKey(xb); e == nil {
				return directKeys{ed, x}, false, nil
			}
		}
	}
	if k, err = newDirectKeys(); err != nil {
		return k, true, err
	}
	b, _ := json.Marshal(directKeyFile{b64e(k.Ed), b64e(k.X.Bytes())})
	return k, true, writeSetupState("direct-identity.json", b)
}

// directCtrl is what is exchanged with the rendezvous server.
type directCtrl struct {
	T        string `json:"t"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Ed       string `json:"ed,omitempty"`
	X        string `json:"x,omitempty"`
	Nonce    string `json:"nonce,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	LAN      string `json:"lan,omitempty"`
	Packet   string `json:"packet,omitempty"`
	TS       int64  `json:"ts,omitempty"`
	Sig      string `json:"sig,omitempty"`
	Error    string `json:"error,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Busy     bool   `json:"busy,omitempty"` // in another call
	Call     string `json:"call,omitempty"` // private or group, while in one
}

func (m directCtrl) signed() []byte {
	return []byte(strings.Join([]string{m.T, m.From, m.To, m.Ed, m.X, m.Nonce, m.Protocol, fmt.Sprint(m.TS)}, "|"))
}

func (k directKeys) sign(m *directCtrl) {
	m.TS = time.Now().Unix()
	m.Sig = b64e(ed25519.Sign(k.Ed, m.signed()))
}

func (m directCtrl) genuine() bool {
	pub, err := b64d(m.Ed)
	sig, err2 := b64d(m.Sig)
	age := time.Since(time.Unix(m.TS, 0))
	return err == nil && err2 == nil && len(pub) == ed25519.PublicKeySize && age < 3*time.Minute && age > -3*time.Minute && ed25519.Verify(pub, m.signed(), sig)
}

// Packet between hotspots: "P2" version kind | epoch 8 | seq 8 | from | to | sealed body.
// The key depends on who sends, who receives and the epoch (random at each start), so the
// sequence number can be the nonce and is never repeated with the same key.
const (
	dkHello = 'H'
	dkAck   = 'h'
	dkCtrl  = 'C'
	dkVoice = 'V'

	dkText    = 'M'
	dkTextAck = 'm'
	dkRead    = 'R' // messages seen on the other screen; versions before R33 ignore it
	dkGroup   = 'G'

	dkFile     = 'F' // offer, also used to ask what is missing
	dkFileData = 'D'
	dkFileAck  = 'f'
)

type directHeader struct {
	kind     byte
	epoch    [8]byte
	seq      uint64
	from, to string
	size     int
}

func directCipher(shared []byte, from, to string, epoch [8]byte) (cipher.AEAD, error) {
	h := sha256.New()
	fmt.Fprintf(h, "PU2PNY-DIRECT-2|%s|%s|", from, to)
	h.Write(epoch[:])
	h.Write(shared)
	block, err := aes.NewCipher(h.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func directNonce(seq uint64) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[4:], seq)
	return n
}

func directSeal(a cipher.AEAD, h directHeader, body []byte) []byte {
	p := make([]byte, 0, 40+len(h.from)+len(h.to)+len(body)+16)
	p = append(p, 'P', '2', 1, h.kind)
	p = append(p, h.epoch[:]...)
	p = binary.BigEndian.AppendUint64(p, h.seq)
	p = append(p, byte(len(h.from)))
	p = append(p, h.from...)
	p = append(p, byte(len(h.to)))
	p = append(p, h.to...)
	return a.Seal(p, directNonce(h.seq), body, p)
}

func directParse(p []byte) (h directHeader, err error) {
	bad := errors.New("pacote inválido")
	if len(p) < 22 || p[0] != 'P' || p[1] != '2' || p[2] != 1 {
		return h, bad
	}
	h.kind, h.epoch, h.seq = p[3], directID8(p[4:12]), binary.BigEndian.Uint64(p[12:20])
	i := 20
	for _, s := range []*string{&h.from, &h.to} {
		if i >= len(p) || i+1+int(p[i]) > len(p) || p[i] > 16 {
			return h, bad
		}
		*s = string(p[i+1 : i+1+int(p[i])])
		i += 1 + int(p[i])
	}
	h.size = i
	return h, nil
}

// replayWindow accepts each sequence number once, with some room for packets that arrive
// out of order.
type replayWindow struct {
	top  uint64
	mask uint64
}

func (w *replayWindow) accept(seq uint64) bool {
	switch {
	case seq > w.top:
		if d := seq - w.top; d < 64 {
			w.mask = w.mask<<d | 1
		} else {
			w.mask = 1
		}
		w.top = seq
		return true
	case w.top-seq >= 64:
		return false
	}
	bit := uint64(1) << (w.top - seq)
	if w.mask&bit != 0 {
		return false
	}
	w.mask |= bit
	return true
}

// ---- Radio frames -----------------------------------------------------------

type directMode struct{ gateway, host int }

var directModes = map[string]directMode{
	"DMR":   {62031, 62032},
	"DSTAR": {20010, 20011},
	"YSF":   {4200, 3200},
}

// directFrame tells whether a packet from MMDVM-Host is voice or data to be sent, and
// whether it is the last one of the transmission.
func directFrame(proto string, p []byte) (ok, end bool) {
	switch proto {
	case "DMR":
		if len(p) == 55 && string(p[:4]) == "DMRD" {
			return true, p[15]&0x3F == 0x22 // terminator with LC
		}
	case "DSTAR":
		if len(p) >= 21 && len(p) <= 60 && string(p[:4]) == "DSRP" {
			return (p[4] == 0x20 && len(p) == 49) || p[4] == 0x21, p[4] == 0x21 && p[7]&0x40 != 0
		}
	case "YSF":
		if len(p) == 155 && string(p[:4]) == "YSFD" {
			return true, p[34]&0x01 != 0
		}
	}
	return false, false
}

// directAdapt makes a frame from another hotspot fit this one.
func directAdapt(proto string, p []byte, c Config) []byte {
	out := append([]byte(nil), p...)
	switch proto {
	case "DMR":
		// Without duplex MMDVM-Host only accepts slot 2.
		if effectiveDuplex(c) && c.DMRSlot == "1" {
			out[15] &^= 0x80
		} else {
			out[15] |= 0x80
		}
	case "DSTAR":
		if out[4] == 0x20 { // the radio only opens for the repeater fields of its own hotspot
			h := out[8:49]
			h[0], h[1], h[2] = 0, 0, 0
			rpt2, rpt1 := pad8(c.Callsign), pad8(c.Callsign)
			rpt2[7], rpt1[7] = strings.ToUpper(nonEmpty(c.DStarLocalMod, "B"))[0], 'G'
			copy(h[3:11], rpt2)
			copy(h[11:19], rpt1)
			copy(h[19:27], pad8("CQCQCQ"))
			crc := dstarHeaderCRC(h[:39])
			h[39], h[40] = byte(crc), byte(crc>>8)
		}
	}
	return out
}

func udpAddr(s string) *net.UDPAddr {
	if s == "" {
		return nil
	}
	a, err := net.ResolveUDPAddr("udp4", s)
	if err != nil || a.Port == 0 {
		return nil
	}
	return a
}

// directCode is what two operators exchange once to talk without the server: callsign,
// public key and four characters that catch a copying mistake.
func directCode(name string, k directKeys) string {
	body := name + "." + base64.RawURLEncoding.EncodeToString(k.X.PublicKey().Bytes())
	return body + "." + codeCheck(body)
}

func codeCheck(s string) string {
	h := sha256.Sum256([]byte("PU2PNY-CODE|" + s))
	return base64.RawURLEncoding.EncodeToString(h[:3])
}

func parseDirectCode(s string) (name, x string, err error) {
	s = strings.Join(strings.Fields(s), "")
	p := strings.Split(s, ".")
	if len(p) != 3 || codeCheck(p[0]+"."+p[1]) != p[2] || !directNameRx.MatchString(p[0]) {
		return "", "", errors.New("código inválido; copie o código inteiro")
	}
	b, err := base64.RawURLEncoding.DecodeString(p[1])
	if err != nil || len(b) != 32 {
		return "", "", errors.New("código inválido; copie o código inteiro")
	}
	return p[0], b64e(b), nil
}
