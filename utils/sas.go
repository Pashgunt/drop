package utils

import (
	"crypto/sha256"
	"encoding/binary"
)

// SAS returns a 6-digit short-authentication-string derived from two
// fingerprints. It is deterministic and order-independent, so both
// peers compute the same value from (ownFP, peerFP). Users verbally
// compare the two displayed SAS codes before trusting first-contact.
//
// Returns "" if either fingerprint is empty.
func SAS(fpA, fpB string) string {
	if fpA == "" || fpB == "" {
		return ""
	}
	a, b := fpA, fpB
	if a > b {
		a, b = b, a
	}
	h := sha256.New()
	h.Write([]byte(a))
	h.Write([]byte{0})
	h.Write([]byte(b))
	sum := h.Sum(nil)
	n := binary.BigEndian.Uint32(sum[:4]) % 1_000_000
	return formatSAS(n)
}

func formatSAS(n uint32) string {
	out := make([]byte, 7)
	out[3] = '-'
	for i := 0; i < 3; i++ {
		out[2-i] = byte('0' + n%10)
		n /= 10
	}
	for i := 0; i < 3; i++ {
		out[6-i] = byte('0' + n%10)
		n /= 10
	}
	return string(out)
}
