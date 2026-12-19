// Package internal holds runtime helpers shared by the usque commands.
//
// 【本文件为停机卡适配新增】TUN 数据泵里的 DNS 目的地址改写。
//
// 【为什么必须做这件事】Android 的 DNS 是运营商内网地址
// （实测 120.80.80.80 / 221.5.88.88 / 2408:8888:0:8888::8）。nativetun 的捕获
// 规则把它们也导进 TUN 之后，Cloudflare 的出口服务器够不到这些内网地址，查询
// 有去无回 —— 表现是「IP 直连的 HTTP 通、要解析域名的 HTTPS 全挂」。
//
// 【怎么做】DNS 报文里只有「查什么域名」，不含「问哪台服务器」（AMY 的
// knowledge/03 早就记过同一条）。所以把 UDP/53 的目的地址改成 1.1.1.1 / 2606:4700:4700::1111，
// 查询语义完全不变；回程再把源地址改回原 DNS IP，让 App 的 socket 仍然按它
// 自己选的服务器地址匹配。
//
// 这比「给 DNS 加主机路由送回物理网卡」更省事：不需要知道 DNS 是谁、不用改
// 路由表、也不受 netd 换表影响。
package internal

import (
	"encoding/binary"
	"net"
	"strconv"
	"sync"
)

const (
	dnsResolveTarget4 = "1.1.1.1"
	dnsResolveTarget6 = "2606:4700:4700::1111"
)

// DNSRewriter rewrites UDP/53 destination addresses on the way into the
// tunnel and rewrites the reply source addresses back on the way out.
type DNSRewriter struct {
	mu      sync.Mutex
	pending map[string]net.IP // "clientIP:port" -> original DNS IP
}

// NewDNSRewriter returns a rewriter ready for use.
func NewDNSRewriter() *DNSRewriter {
	return &DNSRewriter{pending: make(map[string]net.IP)}
}

// Upstream rewrites a DNS query leaving through the TUN. Returns true when the
// packet was modified.
func (d *DNSRewriter) Upstream(pkt []byte) bool {
	info, ok := parseUDP(pkt)
	if !ok || info.dport != 53 {
		return false
	}
	// 【必须拷一份】info.dstIP 是 pkt 里的切片视图；下面马上会原地改写
	// dst，若不拷贝，map 里存的「原 DNS IP」会跟着一起变成 1.1.1.1。
	orig := append(net.IP(nil), info.dstIP...)
	d.mu.Lock()
	d.pending[info.clientKey()] = orig
	d.mu.Unlock()

	if info.isV4 {
		copy(pkt[info.dstIPOff:info.dstIPOff+4], net.ParseIP(dnsResolveTarget4).To4())
	} else {
		copy(pkt[info.dstIPOff:info.dstIPOff+16], net.ParseIP(dnsResolveTarget6).To16())
	}
	fixChecksums(pkt, info)
	return true
}

// Downstream rewrites a DNS reply coming out of the tunnel back to the original
// DNS server address. Returns true when the packet was modified.
func (d *DNSRewriter) Downstream(pkt []byte) bool {
	info, ok := parseUDP(pkt)
	if !ok || info.sport != 53 {
		return false
	}
	k := info.dstKey()
	d.mu.Lock()
	orig, found := d.pending[k]
	if found {
		delete(d.pending, k)
	}
	d.mu.Unlock()
	if !found {
		return false // 不是我们改过的那条应答，原样放行
	}
	if info.isV4 {
		copy(pkt[info.srcIPOff:info.srcIPOff+4], orig.To4())
	} else {
		copy(pkt[info.srcIPOff:info.srcIPOff+16], orig.To16())
	}
	fixChecksums(pkt, info)
	return true
}

// udpInfo carries the offsets and ports decoded from an IP/UDP packet.
type udpInfo struct {
	isV4               bool
	udpOff             int
	srcIPOff, dstIPOff int
	srcIP, dstIP       net.IP
	sport, dport       uint16
}

func (u udpInfo) clientKey() string {
	return u.srcIP.String() + ":" + strconv.Itoa(int(u.sport))
}

func (u udpInfo) dstKey() string {
	return u.dstIP.String() + ":" + strconv.Itoa(int(u.dport))
}

// parseUDP decodes an IP/UDP packet. Only plain IPv4 (no options) and IPv6
// without extension headers are handled — anything else is passed through.
func parseUDP(pkt []byte) (udpInfo, bool) {
	var u udpInfo
	if len(pkt) < 20 {
		return u, false
	}
	switch pkt[0] >> 4 {
	case 4:
		if len(pkt) < 20+8 || pkt[9] != 17 {
			return u, false
		}
		u.isV4 = true
		u.udpOff = 20
		u.srcIPOff, u.dstIPOff = 12, 16
	case 6:
		if len(pkt) < 40+8 || pkt[6] != 17 {
			return u, false
		}
		u.isV4 = false
		u.udpOff = 40
		u.srcIPOff, u.dstIPOff = 8, 24
	default:
		return u, false
	}
	u.srcIP = net.IP(pkt[u.srcIPOff : u.srcIPOff+addrLen(u.isV4)])
	u.dstIP = net.IP(pkt[u.dstIPOff : u.dstIPOff+addrLen(u.isV4)])
	u.sport = binary.BigEndian.Uint16(pkt[u.udpOff : u.udpOff+2])
	u.dport = binary.BigEndian.Uint16(pkt[u.udpOff+2 : u.udpOff+4])
	return u, true
}

func addrLen(isV4 bool) int {
	if isV4 {
		return 4
	}
	return 16
}

// fixChecksums recomputes the IPv4 header checksum (if v4) and the UDP checksum.
func fixChecksums(pkt []byte, u udpInfo) {
	if u.isV4 {
		pkt[10], pkt[11] = 0, 0
		binary.BigEndian.PutUint16(pkt[10:12], checksum(pkt[:20]))
	}
	udpLen := int(binary.BigEndian.Uint16(pkt[u.udpOff+4 : u.udpOff+6]))
	end := u.udpOff + udpLen
	if end > len(pkt) {
		end = len(pkt)
	}
	pkt[u.udpOff+6], pkt[u.udpOff+7] = 0, 0
	sum := sum16(pseudoHeader(pkt, u, udpLen)) + sum16(pkt[u.udpOff:end])
	binary.BigEndian.PutUint16(pkt[u.udpOff+6:u.udpOff+8], checksumFinish(sum))
}

func pseudoHeader(pkt []byte, u udpInfo, udpLen int) []byte {
	b := make([]byte, 0, 40)
	b = append(b, pkt[u.srcIPOff:u.srcIPOff+addrLen(u.isV4)]...)
	b = append(b, pkt[u.dstIPOff:u.dstIPOff+addrLen(u.isV4)]...)
	if u.isV4 {
		b = append(b, 0, 17, byte(udpLen>>8), byte(udpLen))
	} else {
		b = append(b, 0, 0, 0, byte(udpLen>>24), byte(udpLen>>16), byte(udpLen>>8), byte(udpLen), 0, 0, 0, 17)
	}
	return b
}

func sum16(b []byte) uint32 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i : i+2]))
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	return sum
}

func checksumFinish(sum uint32) uint16 {
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func checksum(b []byte) uint16 {
	return checksumFinish(sum16(b))
}
