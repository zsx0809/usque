package internal

import (
	"encoding/binary"
	"net"
	"testing"
)

// buildDNSQuery builds a minimal IPv4/UDP DNS query packet.
func buildDNSQuery(srcIP, dstIP net.IP, sport, dport uint16, payload []byte) []byte {
	total := 20 + 8 + len(payload)
	pkt := make([]byte, total)
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:4], uint16(total))
	pkt[8] = 64
	pkt[9] = 17
	copy(pkt[12:16], srcIP.To4())
	copy(pkt[16:20], dstIP.To4())
	binary.BigEndian.PutUint16(pkt[10:12], checksum(pkt[:20]))

	binary.BigEndian.PutUint16(pkt[20:22], sport)
	binary.BigEndian.PutUint16(pkt[22:24], dport)
	binary.BigEndian.PutUint16(pkt[24:26], uint16(8+len(payload)))
	copy(pkt[28:], payload)
	u, _ := parseUDP(pkt)
	fixChecksums(pkt, u)
	return pkt
}

func TestDNSRewriterUpstreamAndDownstream(t *testing.T) {
	r := NewDNSRewriter()
	client := net.IPv4(172, 16, 0, 2)
	carrierDNS := net.IPv4(120, 80, 80, 80)
	payload := []byte{0xaa, 0xbb, 0x01, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}

	q := buildDNSQuery(client, carrierDNS, 45678, 53, payload)
	if !r.Upstream(q) {
		t.Fatal("Upstream returned false for a DNS query")
	}
	if got := net.IP(q[16:20]).String(); got != "1.1.1.1" {
		t.Fatalf("dst = %s, want 1.1.1.1", got)
	}
	if got := binary.BigEndian.Uint16(q[20:22]); got != 45678 {
		t.Fatalf("sport changed to %d", got)
	}

	// 回程：1.1.1.1:53 -> client:45678（源端口 53）
	reply := buildDNSQuery(net.IPv4(1, 1, 1, 1), client, 53, 45678, []byte{0xaa, 0xbb, 0x81, 0x80, 0, 1, 0, 1, 0, 0, 0, 0})
	if !r.Downstream(reply) {
		t.Fatal("Downstream returned false for a DNS reply")
	}
	if got := net.IP(reply[12:16]).String(); got != "120.80.80.80" {
		t.Fatalf("reply src = %s, want original 120.80.80.80", got)
	}
}

func TestDNSRewriterIgnoresNonDNS(t *testing.T) {
	r := NewDNSRewriter()
	client := net.IPv4(172, 16, 0, 2)
	// 443 端口的 UDP 包不该被改
	pkt := buildDNSQuery(client, net.IPv4(1, 1, 1, 1), 1000, 443, []byte{1, 2, 3, 4})
	if r.Upstream(pkt) {
		t.Fatal("Upstream touched a non-53 UDP packet")
	}
	if got := net.IP(pkt[16:20]).String(); got != "1.1.1.1" {
		t.Fatalf("packet mutated: dst = %s", got)
	}
}
