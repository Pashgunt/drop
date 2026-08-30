package utils

import "time"

const (
	Service       = "_ldrop._udp"
	SenderTimeout = 5 * time.Minute
	QueryInterval = 5 * time.Second
	RetryCount    = 3

	QUICStreamRecvWindow = 8 * (1 << 20)
	QUICConnRecvWindow   = 32 * (1 << 20)
	QUICKeepAlive        = 15 * time.Second

	UDPBufferSize = 7 * (1 << 20)
)
