// Package internal holds runtime helpers shared by the usque commands.
//
// 【本文件为停机卡适配新增】为 usque 自己发出的 socket 打 fwmark。
//
// 为什么需要它：nativetun 建好 TUN 后要把默认路由指向 TUN 才能接管全机流量。
// 但 usque 自己的 MASQUE 隧道（到 Cloudflare 边缘的连接）绝不能也被这条默认
// 路由吞进 TUN —— 那就是自回环，隧道永远建不起来。
//
// 判据只认「这个 socket 是 usque 自己建的」：在 connect() 之前
// setsockopt(SO_MARK)，路由侧用 `ip rule fwmark <mark> lookup <物理表>` 把这些
// 包送回物理网卡。没有 iptables owner 规则、没有 uid/gid 旁路、也不用 eBPF。
package internal

import (
	"context"
	"net"
	"syscall"
)

// Mark is the socket fwmark value applied to usque's own outbound sockets.
// Zero means "disabled" (no mark, no policy routing) — the default, so
// unmodified deployments keep upstream behaviour.
var Mark uint32

// SockBuf is the SO_RCVBUF/SO_SNDBUF size in bytes applied to usque's own
// outbound sockets. Zero leaves the kernel defaults untouched.
//
// 【为什么需要它】外层 TCP 的自动调优在本机被压到 ~340KB 通告窗口，
// RTT 268ms 时把吞吐天花板钉在 ~1.3MB/s。显式给一个 4MB 缓冲后窗口上限
// 抬到 ~15MB/s，让 Cloudflare 放开限速时不会被本地窗口卡住。
// 注意：显式 setsockopt 会关闭 tcp_moderate_rcvbuf 的自动调优，
// 所以这个值必须一次给够。
var SockBuf int

// Dialer returns a net.Dialer carrying the mark. When Mark is 0 the dialer is a
// plain zero-value Dialer, so behaviour is identical to upstream.
func Dialer() *net.Dialer {
	return &net.Dialer{Control: Control()}
}

// ListenUDP mirrors net.ListenUDP but marks the socket when Mark is set.
//
// 【为什么不能直接用 net.ListenUDP】quic-go 的 Transport 需要一个已经建好的
// *net.UDPConn（见 api/masque.go 的 connectTunnelHTTP3），而 net.ListenUDP 没有
// 设置 socket option 的口子。这里用 net.ListenConfig.Control 补上。
func ListenUDP(network string, laddr *net.UDPAddr) (*net.UDPConn, error) {
	if Mark == 0 && SockBuf == 0 {
		return net.ListenUDP(network, laddr)
	}
	lc := net.ListenConfig{Control: Control()}
	var pc net.PacketConn
	var err error
	if laddr == nil {
		pc, err = lc.ListenPacket(context.Background(), network, ":0")
	} else {
		pc, err = lc.ListenPacket(context.Background(), network, laddr.String())
	}
	if err != nil {
		return nil, err
	}
	uc, ok := pc.(*net.UDPConn)
	if !ok {
		_ = pc.Close()
		return nil, &net.OpError{Op: "listen", Net: network, Err: syscall.EINVAL}
	}
	return uc, nil
}
