package main

import (
	"encoding/binary"
	"net"
	"strings"
	"sync/atomic"
	"time"
)

// Zero-dependency RFC 6762 mDNS responder for pu2pny-v2.local (official) and pu2pny.local (old name, still answered).
// Runs in ~0 MB overhead with no D-Bus/Avahi dependency and always resolves to
// the hotspot's active Ethernet, Wi-Fi STA, or Recovery AP IPv4 address.

var (
	mdnsRunning atomic.Bool
	mdnsHosts   = []string{"pu2pny-v2.local", "pu2pny.local"}
)

func activePrimaryIPv4() net.IP {
	for _, ifc := range []string{"eth0", apIface} {
		for _, s := range ipv4Of(ifc) {
			if ip := net.ParseIP(s).To4(); ip != nil && !ip.IsLoopback() {
				return ip
			}
		}
	}
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, ifc := range ifaces {
			if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := ifc.Addrs()
			for _, a := range addrs {
				if ipnet, ok := a.(*net.IPNet); ok {
					if ip4 := ipnet.IP.To4(); ip4 != nil {
						return ip4
					}
				}
			}
		}
	}
	return nil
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

func handleMDNSQuery(pkt []byte, ip4 net.IP) [][]byte {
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
	var replies [][]byte
	for i := 0; i < qdCount && off < len(pkt); i++ {
		name, next, ok := decodeDNSName(pkt, off)
		if !ok || next+4 > len(pkt) {
			break
		}
		qtype := binary.BigEndian.Uint16(pkt[next : next+2])
		off = next + 4
		if qtype != 1 && qtype != 255 { // A or ANY
			continue
		}
		for _, host := range mdnsHosts {
			if name == host {
				replies = append(replies, buildMDNSResponse(txID, host, ip4))
			}
		}
	}
	return replies
}

// announceMDNS repeats the name while the 120 s that computers remember it have not run
// out, so one lost question on the Wi-Fi does not make the panel vanish. When the address
// changes it closes the socket: the new one joins the group on the current network.
func announceMDNS(conn *net.UDPConn, mcast *net.UDPAddr, done <-chan struct{}) {
	first := activePrimaryIPv4()
	for i := 0; ; i++ {
		ip4 := activePrimaryIPv4()
		if !ip4.Equal(first) {
			_ = conn.Close()
			return
		}
		if ip4 != nil && (i < 2 || i%9 == 0) {
			for _, host := range mdnsHosts {
				_, _ = conn.WriteToUDP(buildMDNSResponse(0, host, ip4), mcast)
			}
		}
		select {
		case <-done:
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func startMDNS() {
	mcast := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	for {
		conn, err := net.ListenMulticastUDP("udp4", nil, mcast)
		if err != nil {
			mdnsRunning.Store(false)
			time.Sleep(5 * time.Second)
			continue
		}
		mdnsRunning.Store(true)
		done := make(chan struct{})
		go announceMDNS(conn, mcast, done)
		buf := make([]byte, 1500)
		for {
			n, src, err := conn.ReadFromUDP(buf)
			if err != nil {
				break
			}
			ip4 := activePrimaryIPv4()
			if ip4 == nil {
				continue
			}
			for _, reply := range handleMDNSQuery(buf[:n], ip4) {
				_, _ = conn.WriteToUDP(reply, mcast)
				if src != nil && src.Port != 5353 {
					_, _ = conn.WriteToUDP(reply, src)
				}
			}
		}
		close(done)
		_ = conn.Close()
		mdnsRunning.Store(false)
		time.Sleep(time.Second)
	}
}
