//go:build !linux

package internal

import "net"

// PolicyRoutingConfig is a no-op placeholder on non-Linux platforms.
type PolicyRoutingConfig struct {
	Table       int
	Mark        uint32
	MarkTableV4 int
	MarkTableV6 int
	CaptureV6   bool
}

// ApplyPolicyRouting is unsupported on non-Linux platforms.
func ApplyPolicyRouting(PolicyRoutingConfig, string) error {
	return nil
}

// RemovePolicyRouting is unsupported on non-Linux platforms.
func RemovePolicyRouting(PolicyRoutingConfig) {}

// PhysicalTableFor always returns 0 on non-Linux platforms.
func PhysicalTableFor(net.IP) int { return 0 }
