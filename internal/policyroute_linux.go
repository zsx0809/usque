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
