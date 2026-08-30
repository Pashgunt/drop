package utils

import "time"

const (
	Service           = "_ldrop._tcp"
	DownloadDir       = "./download"
	ChunkSize         = 5 * (1 << 20)
	RangeThreshold    = 50 * (1 << 20)
	SenderTimeout     = 5 * time.Minute
	QueryInterval     = 5 * time.Second
	MaxRangeParallel  = 8
	HTTPHeaderTimeout = 15 * time.Second
	RetryCount        = 3
)
