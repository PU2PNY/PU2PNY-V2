package main

import (
	"encoding/binary"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Zero-dependency RFC 6762 mDNS responder for pu2pny-v2.local (official) and pu2pny.local (old name, still answered).
// Runs in ~0 MB overhead with no D-Bus/Avahi dependency and always resolves to
// the hotspot's active Ethernet, Wi-Fi STA, or Recovery AP IPv4 address.

var (
	mdnsRunning    atomic.Bool
	mdns6Running   atomic.Bool
	mdnsRecv       atomic.Int64
	mdnsQueries    atomic.Int64
	mdnsSent       atomic.Int64
	mdnsDiagMu     sync.Mutex
	mdnsLastErr    string
	mdnsIface      string
	mdnsIP         string
	mdns6StartOnce sync.Once
	mdnsHosts      = []string{"pu2pny-v2.local", "pu2pny.local"}
	mdnsKick       = make(chan struct{}, 1)
)

func setMDNSDiag(iface, ip, errMsg string) {
	mdnsDiagMu.Lock()
	mdnsIface, mdnsIP, mdnsLastErr = iface, ip, errMsg
	mdnsDiagMu.Unlock()
}

func setMDNSErr(errMsg string) {
	mdnsDiagMu.Lock()
	mdnsLastErr = errMsg
	mdnsDiagMu.Unlock()
}

func mdnsDiagMap() map[string]any {
	mdnsDiagMu.Lock()
	iface, ip, lastErr := mdnsIface, mdnsIP, mdnsLastErr
	mdnsDiagMu.Unlock()
	return map[string]any{
		"running":  mdnsRunning.Load(),
		"ipv6":     mdns6Running.Load(),
		"iface":    iface,
		"ip":       ip,
		"host":     mdnsHost(),
		"recv":     mdnsRecv.Load(),
		"queries":  mdnsQueries.Load(),
		"sent":     mdnsSent.Load(),
		"last_err": lastErr,
	}
}

func kickMDNS() {
	select {
	case mdnsKick <- struct{}{}:
	default:
	}
}

func isAPIPv4(ip net.IP) bool {
	return ip != nil && ip.Equal(net.IPv4(10, 43, 0, 1))
}

// unpluggedCable: eth0 keeps its address after the cable is removed. Answering with that
// address would make the panel's name point to nowhere while the Wi-Fi works.
func unpluggedCable(name string, flags net.Flags) bool {
	return name == "eth0" && flags&net.FlagRunning == 0
}

func activePrimaryIfaceAndIP() (*net.Interface, net.IP) {
	for _, name := range []string{"eth0", apIface} {
		if ifi, err := net.InterfaceByName(name); err != nil || unpluggedCable(name, ifi.Flags) {
			continue
		}
		for _, s := range ipv4Of(name) {
			if ip := net.ParseIP(s).To4(); ip != nil && !ip.IsLoopback() {
				ifi, _ := net.InterfaceByName(name)
				return ifi, ip
			}
		}
	}
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, ifc := range ifaces {
			if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || unpluggedCable(ifc.Name, ifc.Flags) {
				continue
			}
			addrs, _ := ifc.Addrs()
			for _, a := range addrs {
				if ipnet, ok := a.(*net.IPNet); ok {
					if ip4 := ipnet.IP.To4(); ip4 != nil {
						ifi := ifc
						return &ifi, ip4
					}
				}
			}
		}
	}
	return nil, nil
}

// mdnsMoved says that the network changed since the socket was opened. The name has to open
// the panel always, so the new address is noticed within a second and never answered late.
func mdnsMoved(ifi *net.Interface, ip net.IP) bool {
	cur, curIP := activePrimaryIfaceAndIP()
	return !curIP.Equal(ip) || (ifi != nil && cur != nil && ifi.Index != cur.Index)
}

func activePrimaryIPv4() net.IP {
	_, ip := activePrimaryIfaceAndIP()
	return ip
}

func configureMDNSSocket(conn *net.UDPConn, ip4 net.IP) {
	v4 := ip4.To4()
	if v4 == nil || conn == nil {
		return
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return
	}
	_ = raw.Control(func(fd uintptr) {
		_ = syscall.SetsockoptInet4Addr(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, [4]byte{v4[0], v4[1], v4[2], v4[3]})
		_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 255)
	})
}

func encodeDNSName(name string) []byte {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	var out []byte
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 {
			continue
		}
		out = append(out, byte(len(label)))
		out = append(out, label...)
	}
	out = append(out, 0)
	return out
}

func decodeDNSName(pkt []byte, off int) (string, int, bool) {
	var labels []string
	cur := off
	jumped := false
	nextOff := off
	for steps := 0; steps < 64 && cur < len(pkt); steps++ {
		l := int(pkt[cur])
		if l == 0 {
			if !jumped {
				nextOff = cur + 1
			}
			return strings.ToLower(strings.Join(labels, ".")), nextOff, true
		}
		if l&0xC0 == 0xC0 {
			if cur+1 >= len(pkt) {
				return "", 0, false
			}
			ptr := int(binary.BigEndian.Uint16(pkt[cur:cur+2]) & 0x3FFF)
			if !jumped {
				nextOff = cur + 2
				jumped = true
			}
			cur = ptr
			continue
		}
		cur++
		if cur+l > len(pkt) {
			return "", 0, false
		}
		labels = append(labels, string(pkt[cur:cur+l]))
		cur += l
	}
	return "", 0, false
}

func buildMDNSResponse(txID uint16, name string, ip4 net.IP) []byte {
	qname := encodeDNSName(name)
	buf := make([]byte, 12, 12+len(qname)+16)
	binary.BigEndian.PutUint16(buf[0:2], txID)
	binary.BigEndian.PutUint16(buf[2:4], 0x8400) // Response + Authoritative
	binary.BigEndian.PutUint16(buf[6:8], 1)      // ANCOUNT = 1
	buf = append(buf, qname...)
	var rr [10]byte
	binary.BigEndian.PutUint16(rr[0:2], 1)      // Type A
	binary.BigEndian.PutUint16(rr[2:4], 0x8001) // Class IN + Cache Flush
	binary.BigEndian.PutUint32(rr[4:8], 120)    // TTL 120s
	binary.BigEndian.PutUint16(rr[8:10], 4)     // RDLENGTH 4
	buf = append(buf, rr[:]...)
	buf = append(buf, ip4.To4()...)
	return buf
}

// mdnsNoRecord says that the name exists but has no such record (RFC 6762, 6.1). Without it
// a computer that also asks for an IPv6 address waits, and may give up on the name.
func mdnsNoRecord(txID uint16, name string) []byte {
	return mdnsNoRecordWithA(txID, name, nil)
}

// mdnsNoRecordWithA sends an NSEC answer (RFC 6762, 6.1) for non-A queries such as AAAA,
// and optionally attaches the A record in the Additional section (ARCOUNT=1) so dual-stack
// resolvers immediately learn the hotspot's IPv4 address.
func mdnsNoRecordWithA(txID uint16, name string, ip4 net.IP) []byte {
	qname := encodeDNSName(name)
	v4 := ip4.To4()
	buf := make([]byte, 12, 12+3*len(qname)+27)
	binary.BigEndian.PutUint16(buf[0:2], txID)
	binary.BigEndian.PutUint16(buf[2:4], 0x8400)
	binary.BigEndian.PutUint16(buf[6:8], 1) // ANCOUNT = 1 (NSEC)
	if v4 != nil {
		binary.BigEndian.PutUint16(buf[10:12], 1) // ARCOUNT = 1 (Additional A)
	}
	buf = append(buf, qname...)
	buf = append(buf, 0, 47, 0x80, 1, 0, 0, 0, 120) // NSEC, IN + flush, 120 s
	buf = binary.BigEndian.AppendUint16(buf, uint16(len(qname)+3))
	buf = append(buf, qname...)
	buf = append(buf, 0, 1, 0x40) // only type A exists
	if v4 != nil {
		buf = append(buf, qname...)
		var rr [10]byte
		binary.BigEndian.PutUint16(rr[0:2], 1)      // Type A
		binary.BigEndian.PutUint16(rr[2:4], 0x8001) // Class IN + Cache Flush
		binary.BigEndian.PutUint32(rr[4:8], 120)    // TTL 120s
		binary.BigEndian.PutUint16(rr[8:10], 4)     // RDLENGTH 4
		buf = append(buf, rr[:]...)
		buf = append(buf, v4...)
	}
	return buf
}

// legacyMDNS turns an answer into the plain DNS form that simple resolvers expect: with
// the question, without the flush bit and to be remembered for only 10 s (RFC 6762, 6.7).
func legacyMDNS(query, reply []byte) []byte {
	name, next, ok := decodeDNSName(query, 12)
	if !ok || next+4 > len(query) || binary.BigEndian.Uint16(query[4:6]) != 1 {
		return reply
	}
	q := append(encodeDNSName(name), query[next:next+4]...)
	out := append([]byte(nil), reply[:12]...)
	binary.BigEndian.PutUint16(out[4:6], 1)
	out = append(append(out, q...), reply[12:]...)
	rr := 12 + len(q) + len(encodeDNSName(name))
	if rr+8 > len(out) {
		return reply
	}
	out[rr+2] &^= 0x80
	binary.BigEndian.PutUint32(out[rr+4:rr+8], 10)
	return out
}

type mdnsReply struct {
	pkt     []byte
	unicast bool
}

// mdnsAnswerFor: on its own network the hotspot is alone, so every name of the family opens it.
func mdnsAnswerFor(ip4 net.IP) []string {
	if !isAPIPv4(ip4) {
		return mdnsName.names()
	}
	all := append([]string(nil), mdnsHosts...)
	for n := 2; n <= mdnsLast; n++ {
		all = append(all, mdnsNumbered(n))
	}
	return all
}

func handleMDNSQueryDetailed(pkt []byte, ip4 net.IP) []mdnsReply {
	if len(pkt) < 12 || ip4 == nil || ip4.To4() == nil {
		return nil
	}
	flags := binary.BigEndian.Uint16(pkt[2:4])
	if flags&0x8000 != 0 {
		return nil // ignore responses
	}
	txID := binary.BigEndian.Uint16(pkt[0:2])
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	off := 12
	var replies []mdnsReply
	for i := 0; i < qdCount && off < len(pkt); i++ {
		name, next, ok := decodeDNSName(pkt, off)
		if !ok || next+4 > len(pkt) {
			break
		}
		qtype := binary.BigEndian.Uint16(pkt[next : next+2])
		qclass := binary.BigEndian.Uint16(pkt[next+2 : next+4])
		unicast := qclass&0x8000 != 0
		off = next + 4
		for _, host := range mdnsAnswerFor(ip4) {
			if name != host {
				continue
			}
			var p []byte
			if qtype != 1 && qtype != 255 { // neither A nor ANY
				p = mdnsNoRecordWithA(txID, host, ip4)
			} else {
				p = buildMDNSResponse(txID, host, ip4)
			}
			replies = append(replies, mdnsReply{pkt: p, unicast: unicast})
		}
	}
	return replies
}

func handleMDNSQuery(pkt []byte, ip4 net.IP) [][]byte {
	detailed := handleMDNSQueryDetailed(pkt, ip4)
	if len(detailed) == 0 {
		return nil
	}
	replies := make([][]byte, 0, len(detailed))
	for _, r := range detailed {
		replies = append(replies, r.pkt)
	}
	return replies
}

type mdnsHeard struct {
	mu sync.Mutex
	at time.Time
}

func (h *mdnsHeard) touch() {
	h.mu.Lock()
	h.at = time.Now()
	h.mu.Unlock()
}

func (h *mdnsHeard) idleFor() time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.at.IsZero() {
		return 0
	}
	return time.Since(h.at)
}

// announceMDNS chooses the name and repeats it while the 120 s that computers remember it
// have not run out, so one lost question on the Wi-Fi does not make the panel vanish. When
// the address changes, or nothing was heard for some minutes, it closes the socket: the new
// one joins the group again on the current network.
func announceMDNS(conn *net.UDPConn, mcast *net.UDPAddr, firstIfi *net.Interface, first net.IP, ready *atomic.Bool, heard *mdnsHeard, done <-chan struct{}) {
	ask := func(q []byte) {
		if _, err := conn.WriteToUDP(q, mcast); err == nil {
			mdnsSent.Add(1)
		}
	}
	onAP := isAPIPv4(first)
	if first != nil && !onAP {
		mdnsName.choose(ask)
	}
	ready.Store(true)
	if first != nil && !onAP {
		for k := 0; k < 2; k++ {
			for _, host := range mdnsName.names() {
				ask(buildMDNSResponse(0, host, first))
			}
			if k == 0 {
				select {
				case <-done:
					return
				case <-mdnsKick:
					_ = conn.Close()
					return
				case <-time.After(time.Second):
				}
			}
		}
	}
	for i := 0; ; i++ {
		ip4 := first
		if mdnsMoved(firstIfi, first) || heard.idleFor() > 5*time.Minute {
			_ = conn.Close()
			return
		}
		if ip4 != nil && !isAPIPv4(ip4) {
			before := strings.Join(mdnsName.names(), " ")
			mdnsName.review(ip4, ask)
			names := mdnsName.names()
			if i < 3 || i%4 == 0 || before != strings.Join(names, " ") {
				for _, host := range names {
					ask(buildMDNSResponse(0, host, ip4))
				}
				ask(mdnsQuestion(mdnsHosts[0])) // another hotspot with this name shows up
			}
		}
		for k := 0; k < 5; k++ {
			select {
			case <-done:
				return
			case <-mdnsKick:
				_ = conn.Close()
				return
			case <-time.After(time.Second):
			}
			if mdnsMoved(firstIfi, first) {
				_ = conn.Close()
				return
			}
		}
	}
}

func startMDNS6() {
	mcast6 := &net.UDPAddr{IP: net.ParseIP("ff02::fb"), Port: 5353}
	for {
		ifi, ip4 := activePrimaryIfaceAndIP()
		if ip4 == nil {
			mdns6Running.Store(false)
			time.Sleep(2 * time.Second)
			continue
		}
		conn, err := net.ListenMulticastUDP("udp6", ifi, mcast6)
		if err != nil && ifi != nil {
			conn, err = net.ListenMulticastUDP("udp6", nil, mcast6)
		}
		if err != nil {
			mdns6Running.Store(false)
			time.Sleep(10 * time.Second)
			continue
		}
		mdns6Running.Store(true)
		done := make(chan struct{})
		go func(firstIfi *net.Interface, firstIP net.IP) {
			for {
				select {
				case <-done:
					return
				case <-time.After(time.Second):
					if mdnsMoved(firstIfi, firstIP) {
						_ = conn.Close()
						return
					}
				}
			}
		}(ifi, ip4)
		buf := make([]byte, 9000)
		for {
			n, src, err := conn.ReadFromUDP(buf)
			if err != nil {
				break
			}
			mdnsRecv.Add(1)
			replies := handleMDNSQueryDetailed(buf[:n], ip4)
			if len(replies) == 0 {
				continue
			}
			if mdnsMoved(ifi, ip4) {
				break // never teach the old address; the new one is announced at once
			}
			mdnsQueries.Add(1)
			for _, reply := range replies {
				mcastReply := append([]byte(nil), reply.pkt...)
				if len(mcastReply) >= 2 {
					mcastReply[0], mcastReply[1] = 0, 0
				}
				if _, err := conn.WriteToUDP(mcastReply, mcast6); err == nil {
					mdnsSent.Add(1)
				}
				if src != nil && src.Port != 5353 {
					if _, err := conn.WriteToUDP(legacyMDNS(buf[:n], reply.pkt), src); err == nil {
						mdnsSent.Add(1)
					}
				} else if src != nil && reply.unicast {
					if _, err := conn.WriteToUDP(reply.pkt, src); err == nil {
						mdnsSent.Add(1)
					}
				}
			}
		}
		close(done)
		_ = conn.Close()
		mdns6Running.Store(false)
		time.Sleep(500 * time.Millisecond)
	}
}

func startMDNS() {
	mdns6StartOnce.Do(func() { go startMDNS6() })
	mcast := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	for {
		ifi, ip4 := activePrimaryIfaceAndIP()
		if ip4 == nil {
			mdnsRunning.Store(false)
			setMDNSDiag("", "", "no_ipv4")
			select {
			case <-mdnsKick:
			case <-time.After(time.Second):
			}
			continue
		}
		conn, err := net.ListenMulticastUDP("udp4", ifi, mcast)
		if err != nil && ifi != nil {
			conn, err = net.ListenMulticastUDP("udp4", nil, mcast)
		}
		if err != nil {
			mdnsRunning.Store(false)
			setMDNSDiag("", ip4.String(), err.Error())
			select {
			case <-mdnsKick:
			case <-time.After(5 * time.Second):
			}
			continue
		}
		configureMDNSSocket(conn, ip4)
		ifName := ""
		if ifi != nil {
			ifName = ifi.Name
		}
		setMDNSDiag(ifName, ip4.String(), "")
		mdnsRunning.Store(true)
		done := make(chan struct{})
		var ready atomic.Bool
		var heard mdnsHeard
		heard.touch()
		go announceMDNS(conn, mcast, ifi, ip4, &ready, &heard, done)
		buf := make([]byte, 9000)
		for {
			n, src, err := conn.ReadFromUDP(buf)
			if err != nil {
				setMDNSErr(err.Error())
				break
			}
			mdnsRecv.Add(1)
			heard.touch()
			mdnsName.heard(buf[:n])
			if !ready.Load() {
				continue
			}
			replies := handleMDNSQueryDetailed(buf[:n], ip4)
			if len(replies) == 0 {
				continue
			}
			if mdnsMoved(ifi, ip4) {
				break // never teach the old address; the new one is announced at once
			}
			mdnsQueries.Add(1)
			for _, reply := range replies {
				mcastReply := append([]byte(nil), reply.pkt...)
				if len(mcastReply) >= 2 {
					mcastReply[0], mcastReply[1] = 0, 0 // RFC 6762 §18.1
				}
				if _, err := conn.WriteToUDP(mcastReply, mcast); err == nil {
					mdnsSent.Add(1)
				}
				if src != nil && src.Port != 5353 {
					if _, err := conn.WriteToUDP(legacyMDNS(buf[:n], reply.pkt), src); err == nil {
						mdnsSent.Add(1)
					}
				} else if src != nil && reply.unicast {
					if _, err := conn.WriteToUDP(reply.pkt, src); err == nil {
						mdnsSent.Add(1)
					}
				}
			}
		}
		close(done)
		_ = conn.Close()
		mdnsRunning.Store(false)
		time.Sleep(300 * time.Millisecond)
	}
}
