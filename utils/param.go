package utils

import "time"

const (
	Service       = "_ldrop._udp"
	QueryInterval = 5 * time.Second
	RetryCount    = 3

	QUICStreamRecvWindow = 8 * (1 << 20)
	QUICConnRecvWindow   = 32 * (1 << 20)
	QUICKeepAlive        = 15 * time.Second

	UDPBufferSize = 7 * (1 << 20)

	// SenderTimeout bounds the whole send session only as a hard safety net.
	// Day-to-day cancellation is driven by InitialPeerTimeout / IdleTimeout.
	SenderTimeout = 24 * time.Hour

	// InitialPeerTimeout is how long a sender waits for the first receiver
	// to attach after the mDNS announcement. If nobody acks within this
	// window the session is cancelled.
	InitialPeerTimeout = 5 * time.Minute

	// IdleTimeout is how long an active transfer may stall (zero bytes
	// moving) before the sender aborts it.
	IdleTimeout = 2 * time.Minute

	// DedupTTL is how long a seen-mDNS entry is suppressed before it can
	// trigger another handleTransfer.
	DedupTTL = 5 * time.Minute

	// ReceiveConcurrency caps how many incoming offers are processed in
	// parallel. Protects against mDNS flood.
	ReceiveConcurrency = 8

	// FingerprintCacheCap bounds the per-addr fingerprint cache on the
	// client to prevent unbounded growth.
	FingerprintCacheCap = 128

	// ManifestWaitTimeout bounds how long /manifest waits for background
	// hashing to finish before returning what it has.
	ManifestWaitTimeout = 10 * time.Second

	// MaxArchiveEntries bounds the number of tar entries we will unpack
	// from a /archive stream. Protects against a malicious sender that
	// ships an archive with millions of inodes.
	MaxArchiveEntries = 1 << 20 // ~1M

	// MaxArchiveBytes bounds the total uncompressed size we will write
	// while unpacking a /archive stream. Protects against lz4-style
	// decompression bombs.
	MaxArchiveBytes int64 = 100 << 30 // 100 GiB

	// MaxJSONBody bounds JSON request bodies we will decode on
	// peer/manifest/checksum handlers. Prevents a malicious peer from
	// pinning memory with an oversized body.
	MaxJSONBody int64 = 64 << 10 // 64 KiB

	// AckTimeout / ManifestTimeout / ChecksumTimeout are per-phase
	// deadlines in handleTransfer. They bound how long one stalled
	// sender can occupy a receive worker slot.
	AckTimeout      = 20 * time.Second
	ManifestTimeout = 30 * time.Second
	ChecksumTimeout = 30 * time.Second
)
