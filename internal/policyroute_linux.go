//go:build linux

package internal

import (
	"fmt"
	"net"

	"github.com/vishvananda/netlink"
)

// PolicyRoutingConfig describes how nativetun steers system traffic into the
// TUN device while keeping usque's own tunnel traffic on the physical link.
type PolicyRoutingConfig struct {
	// Table holds the default-via-TUN route. Zero disables policy routing.
	Table int
	// Mark is the fwmark applied to usque's own sockets.
	Mark uint32
	// MarkTableV4 / MarkTableV6 are the routing tables Android's netd currently
	// uses for the endpoint's physical path, one per family. Discovered via
	// RouteGet at setup time (netd renumbers them on network change).
	// A zero value means "that family is not routed through the tunnel".
	MarkTableV4 int
	MarkTableV6 int
	// CaptureV6 installs the IPv6 capture rule and default route (requires the
	// tunnel to carry IPv6).
	CaptureV6 bool
	// BypassDests are IPs that must NOT go through the tunnel: the system's
	// DNS servers (discovered from Android's netd at startup) belong here.
	//
	// 【为什么 DNS 必须绕开隧道】Android 的 DNS 是运营商内网地址
	// （实测 120.80.80.80 / 221.5.88.88 / 2408:8888:0:8888::8）。捕获规则把它们
	// 也导进 TUN 之后，Cloudflare 的出口服务器够不到这些内网地址，查询有去无回
	// —— 表现是"IP 直连的 HTTP 通、需要解析域名的 HTTPS 全挂"。
	// 停机卡的 UDP 门禁只认目的端口 53，DNS 直连本来是通的，所以让它们走物理网卡。
	BypassDests []net.IP
}

const (
	// markPriority sits ahead of Android's own rules (10000-32000) so our
	// marked sockets win over the capture rule below.
	markPriority = 8000
	// capturePriority sits ahead of Android's per-network rules (10000+) so
	// every unmarked packet is steered into the TUN.
	capturePriority = 9000
)

// newRule returns a netlink.Rule with the sentinel defaults NewRule() sets
// (Priority/Goto/Flow = -1, Suppress* = -1).
//
// 【必须用它，不能写 &netlink.Rule{}】netlink 的 ruleHandle 里
// `if rule.Goto >= 0 { msg.Type = FR_ACT_GOTO }` —— 零值 Goto=0 会让每条规则
// 都被编码成「goto 动作」，内核直接回 EINVAL（实测：
// `add mark rule (family 2): invalid argument`）。Flow 同理（`>= 0` 时写
// FRA_FLOW=0）。
func newRule() *netlink.Rule {
	return netlink.NewRule()
}

// ApplyPolicyRouting installs the ip rule / route pieces. Idempotent: any
// stale objects of the same priority/table are removed first.
//
// Rules are evaluated in priority order:
//
//	mark=<mark> lookup <MarkTable>   (usque's own sockets → physical link)
//	lookup <Table>                   (everything else → TUN)
func ApplyPolicyRouting(cfg PolicyRoutingConfig, devName string) error {
	if cfg.Table == 0 {
		return nil
	}
	if cfg.Mark == 0 || cfg.MarkTableV4 == 0 {
		return fmt.Errorf("policy routing: mark (%d) and mark table (%d) must be non-zero", cfg.Mark, cfg.MarkTableV4)
	}
	link, err := netlink.LinkByName(devName)
	if err != nil {
		return fmt.Errorf("policy routing: link %s: %w", devName, err)
	}

	mask := uint32(0xffffffff)
	// 【必须两族各一条 mark 规则】ip rule 是分协议族的独立表；只装 v4 那条，
	// IPv6 的 usque 隧道连接就会被下方的 v6 捕获规则导进 TUN —— 自回环。
	markTables := []struct {
		family int
		table  int
	}{
		{netlink.FAMILY_V4, cfg.MarkTableV4},
		{netlink.FAMILY_V6, cfg.MarkTableV6},
	}
	for _, mt := range markTables {
		if mt.table == 0 {
			continue
		}
		markRule := newRule()
		markRule.Priority = markPriority
		markRule.Family = mt.family
		markRule.Mark = cfg.Mark
		markRule.Mask = &mask
		markRule.Table = mt.table
		_ = netlink.RuleDel(markRule)
		if err := netlink.RuleAdd(markRule); err != nil {
			return fmt.Errorf("policy routing: add mark rule (family %d): %w", mt.family, err)
		}
	}

	families := []int{netlink.FAMILY_V4}
	if cfg.CaptureV6 {
		families = append(families, netlink.FAMILY_V6)
	}
	for _, fam := range families {
		rule := newRule()
		rule.Priority = capturePriority
		rule.Family = fam
		rule.Table = cfg.Table
		_ = netlink.RuleDel(rule)
		if err := netlink.RuleAdd(rule); err != nil {
			return fmt.Errorf("policy routing: add capture rule (family %d): %w", fam, err)
		}
		route := &netlink.Route{
			LinkIndex: link.Attrs().Index,
			Table:     cfg.Table,
			Scope:     netlink.SCOPE_LINK,
			Family:    fam,
		}
		if fam == netlink.FAMILY_V4 {
			_, dst, _ := net.ParseCIDR("0.0.0.0/0")
			route.Dst = dst
		} else {
			_, dst, _ := net.ParseCIDR("::/0")
			route.Dst = dst
		}
		if err := netlink.RouteReplace(route); err != nil {
			return fmt.Errorf("policy routing: add default route via %s (family %d): %w", devName, fam, err)
		}
	}

	// 4. DNS 服务器走物理网卡（/32 与 /128 主机路由，优先级高于默认路由）。
	//
	// 【为什么用主机路由而不是 ip rule】实测本机内核的 iproute2 不支持
	// `ip rule add dport`（"argument dport is wrong"），没有按端口匹配的规则
	// 可写。而 DNS 是"特定 IP"而不是"特定端口"：运营商 DNS 只有那几个地址，
	// 给它们配一条更精确的路由就够了，且不改任何 iptables/owner 规则。
	for _, ip := range cfg.BypassDests {
		if ip == nil {
			continue
		}
		physTable := cfg.MarkTableV4
		family := netlink.FAMILY_V4
		if ip.To4() == nil {
			physTable = cfg.MarkTableV6
			family = netlink.FAMILY_V6
		}
		if physTable == 0 {
			continue // 该协议族没有物理表（如没开 v6），跳过
		}
		proute, err := netlink.RouteGet(ip)
		if err != nil || len(proute) == 0 {
			continue
		}
		via := proute[0]
		hostRoute := &netlink.Route{
			LinkIndex: via.LinkIndex,
			Dst:       &net.IPNet{IP: ip, Mask: maskFor(ip)},
			Table:     cfg.Table,
			Family:    family,
			Scope:     netlink.SCOPE_LINK,
		}
		if err := netlink.RouteReplace(hostRoute); err != nil {
			return fmt.Errorf("policy routing: add DNS bypass route for %s: %w", ip, err)
		}
	}
	return nil
}

// RemovePolicyRouting undoes ApplyPolicyRouting. Missing objects are ignored.
func RemovePolicyRouting(cfg PolicyRoutingConfig) {
	if cfg.Table == 0 {
		return
	}
	if cfg.Mark != 0 {
		mask := uint32(0xffffffff)
		for _, mt := range []struct {
			family int
			table  int
		}{
			{netlink.FAMILY_V4, cfg.MarkTableV4},
			{netlink.FAMILY_V6, cfg.MarkTableV6},
		} {
			if mt.table == 0 {
				continue
			}
			delRule := newRule()
			delRule.Priority = markPriority
			delRule.Family = mt.family
			delRule.Mark = cfg.Mark
			delRule.Mask = &mask
			delRule.Table = mt.table
			_ = netlink.RuleDel(delRule)
		}
	}
	delV4 := newRule()
	delV4.Priority = capturePriority
	delV4.Family = netlink.FAMILY_V4
	delV4.Table = cfg.Table
	_ = netlink.RuleDel(delV4)
	delV6 := newRule()
	delV6.Priority = capturePriority
	delV6.Family = netlink.FAMILY_V6
	delV6.Table = cfg.Table
	_ = netlink.RuleDel(delV6)
	// 【RouteDel 必须给 Dst】netlink 的 prepareRouteReq 在 Dst/Src/Gw 全空时
	// 直接返回 "either Dst.IP, Src.IP or Gw must be set" —— 不给 Dst 的删除
	// 是静默失败的，表里的默认路由会一直留着，直到表被 flush。
	if _, dst, err := net.ParseCIDR("0.0.0.0/0"); err == nil {
		_ = netlink.RouteDel(&netlink.Route{Table: cfg.Table, Family: netlink.FAMILY_V4, Dst: dst})
	}
	if cfg.CaptureV6 {
		if _, dst, err := net.ParseCIDR("::/0"); err == nil {
			_ = netlink.RouteDel(&netlink.Route{Table: cfg.Table, Family: netlink.FAMILY_V6, Dst: dst})
		}
	}
	// DNS 主机路由与默认路由一起清掉（flush 表更省事，但那是破坏性的；
	// 这里只删自己加的那些）。
	for _, ip := range cfg.BypassDests {
		if ip == nil {
			continue
		}
		_ = netlink.RouteDel(&netlink.Route{
			Table:  cfg.Table,
			Dst:    &net.IPNet{IP: ip, Mask: maskFor(ip)},
			Family: netlink.FAMILY_V4,
		})
	}
}

// maskFor returns the host mask (32 or 128 bits) for ip.
func maskFor(ip net.IP) net.IPMask {
	if ip.To4() != nil {
		return net.CIDRMask(32, 32)
	}
	return net.CIDRMask(128, 128)
}

// PhysicalTableFor returns the routing table netd currently uses for traffic
// toward dst, or 0 when the lookup fails.
//
// 【现查而不是写死】Android 的物理表号（rmnet_data0 → 1031 之类）由 netd
// 动态生成，重启或切网就变。写死表号 = 换张卡就自回环。
func PhysicalTableFor(dst net.IP) int {
	if dst == nil {
		return 0
	}
	routes, err := netlink.RouteGet(dst)
	if err != nil || len(routes) == 0 {
		return 0
	}
	return routes[0].Table
}
