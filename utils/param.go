package utils

import "time"

const (
	Service       = "_ldrop._udp"
	SenderTimeout = 5 * time.Minute
	QueryInterval = 5 * time.Second
	RetryCount    = 3

	// QUIC-тюнинг: дефолты quic-go (512K/3M) на LAN тесноваты.
	QUICStreamRecvWindow = 8 * (1 << 20)  // 8 MiB на стрим
	QUICConnRecvWindow   = 32 * (1 << 20) // 32 MiB на соединение
	QUICKeepAlive        = 15 * time.Second

	// UDPBufferSize: рекомендованный quic-go размер для избежания
	// packet drop на высокой пропускной. На macOS/Linux по умолчанию
	// 208 KiB; поднимаем через SetReadBuffer/SetWriteBuffer.
	UDPBufferSize = 7 * (1 << 20) // 7 MiB
)
