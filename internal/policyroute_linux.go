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
	// MarkTable is the routing table Android's netd currently uses for the
	// endpoint's physical path (discovered via RouteGet, not hardcoded).
	MarkTable int
	// Family is the address family of the endpoint (netlink.FAMILY_V4 / V6);
	// the mark rule only applies to that family.
	Family int
	// CaptureV6 also installs an IPv6 capture rule (requires the tunnel to
	// carry IPv6).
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
	if cfg.Mark == 0 || cfg.MarkTable == 0 {
		return fmt.Errorf("policy routing: mark (%d) and mark table (%d) must be non-zero", cfg.Mark, cfg.MarkTable)
	}
	link, err := netlink.LinkByName(devName)
	if err != nil {
		return fmt.Errorf("policy routing: link %s: %w", devName, err)
	}

	mask := uint32(0xffffffff)
	markRule := &netlink.Rule{
		Priority: markPriority,
		Family:   cfg.Family,
		Mark:     cfg.Mark,
		Mask:     &mask,
		Table:    cfg.MarkTable,
	}
	_ = netlink.RuleDel(markRule)
	if err := netlink.RuleAdd(markRule); err != nil {
		return fmt.Errorf("policy routing: add mark rule: %w", err)
	}

	families := []int{netlink.FAMILY_V4}
	if cfg.CaptureV6 {
		families = append(families, netlink.FAMILY_V6)
	}
	for _, fam := range families {
		rule := &netlink.Rule{Priority: capturePriority, Family: fam, Table: cfg.Table}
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
		_ = netlink.RuleDel(&netlink.Rule{
			Priority: markPriority,
			Family:   cfg.Family,
			Mark:     cfg.Mark,
			Mask:     &mask,
			Table:    cfg.MarkTable,
		})
	}
	_ = netlink.RuleDel(&netlink.Rule{Priority: capturePriority, Family: netlink.FAMILY_V4, Table: cfg.Table})
	_ = netlink.RuleDel(&netlink.Rule{Priority: capturePriority, Family: netlink.FAMILY_V6, Table: cfg.Table})
	_ = netlink.RouteDel(&netlink.Route{Table: cfg.Table, Family: netlink.FAMILY_V4})
	_ = netlink.RouteDel(&netlink.Route{Table: cfg.Table, Family: netlink.FAMILY_V6})
}

// FamilyOf maps an IP to a netlink address family.
func FamilyOf(ip net.IP) int {
	if ip == nil || ip.To4() == nil {
		return netlink.FAMILY_V6
	}
	return netlink.FAMILY_V4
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
