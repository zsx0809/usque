//go:build !linux

package internal

import "net"

// PolicyRoutingConfig is a no-op placeholder on non-Linux platforms.
type PolicyRoutingConfig struct {
	Table     int
	Mark      uint32
	MarkTable int
	Family    int
	CaptureV6 bool
}

// ApplyPolicyRouting is unsupported on non-Linux platforms.
func ApplyPolicyRouting(PolicyRoutingConfig, string) error {
	return nil
}

// RemovePolicyRouting is unsupported on non-Linux platforms.
func RemovePolicyRouting(PolicyRoutingConfig) {}

// PhysicalTableFor always returns 0 on non-Linux platforms.
func PhysicalTableFor(net.IP) int { return 0 }

// FamilyOf maps an IP to the address-family numbers used by the netlink API.
func FamilyOf(ip net.IP) int {
	if ip == nil || ip.To4() == nil {
		return 10 // AF_INET6
	}
	return 2 // AF_INET
}
