package api

import (
	"crypto/tls"
	"fmt"
	"log"
)

// RequirePQ makes every handshake fail unless a post-quantum hybrid key
// exchange is negotiated. It is set from the --require-pq flag.
var RequirePQ bool

// NoPQ restricts the client to classical curves (P-256 only), dropping the
// ML-KEM hybrid key shares. Set from --no-pq.
//
// 【为什么需要】混合 PQ 的 key share 约 1.2KB，把 ClientHello 顶到 ~1496 字节，
// 超过停机卡的 MTU 1400 被网关 RST。钉死 P-256 后 ClientHello 只有 458 字节。
var NoPQ bool

// pqCurves are the hybrid/PQ key exchange groups offered in strict mode.
var pqCurves = []tls.CurveID{
	tls.X25519MLKEM768,
	tls.SecP256r1MLKEM768,
	tls.SecP384r1MLKEM1024,
}

// defaultCurves is offered when --require-pq is not set: the PQ hybrids first,
// then the NIST curves the official client also offers (P-256:P-384:P-521).
// Cloudflare accepts each of them alone (verified against the live endpoint).
var defaultCurves = append(append([]tls.CurveID{}, pqCurves...),
	tls.CurveP384,
	tls.CurveP521,
	tls.CurveP256,
)

// NoPQCurves drops the hybrid/PQ groups, leaving a single classical P-256 key
// share. The hybrid share is ~1.2KB and pushes the ClientHello to ~1496 bytes,
// past the 1400-byte MTU of some carriers → gateway resets the connection.
var NoPQCurves = []tls.CurveID{tls.CurveP256}

// IsPQCurve reports whether id is a (hybrid) ML-KEM key exchange group.
func IsPQCurve(id tls.CurveID) bool {
	switch id {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024, tls.MLKEM1024:
		return true
	}
	return false
}

// checkKeyExchange logs the negotiated key exchange and, in strict mode,
// rejects non-PQ ones. what is a short label for the log line.
func checkKeyExchange(what string, state tls.ConnectionState) error {
	if IsPQCurve(state.CurveID) {
		log.Printf("%s: TLS key exchange %v (post-quantum hybrid)", what, state.CurveID)
		return nil
	}
	if RequirePQ {
		return fmt.Errorf("%s: negotiated key exchange %v is not post-quantum and --require-pq is set", what, state.CurveID)
	}
	log.Printf("WARNING: %s: TLS key exchange %v is NOT post-quantum", what, state.CurveID)
	return nil
}
