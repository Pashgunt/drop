package app

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"ldrop/config"
	"ldrop/dto"
	"ldrop/handler"
	"ldrop/server"
	"ldrop/service"
	"ldrop/utils"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type ActiveSend struct {
	ID       string
	Session  *dto.ShareSession
	Progress *utils.Progress
	cancel   func()
}

type Sender struct {
	fileHandler *handler.FileHandler
	fileService *service.FileService
	cfg         *config.Config
	tlsConf     *tls.Config
	history     *History

	mu     sync.Mutex
	active map[string]*ActiveSend
}

func NewSender(
	fileHandler *handler.FileHandler,
	fileService *service.FileService,
	cfg *config.Config,
	tlsConf *tls.Config,
	history *History,
) *Sender {
	return &Sender{
		fileHandler: fileHandler,
		fileService: fileService,
		cfg:         cfg,
		tlsConf:     tlsConf,
		history:     history,
		active:      make(map[string]*ActiveSend),
	}
}

func (s *Sender) Send(ctx context.Context, session *dto.ShareSession) (string, error) {
	sendCtx, sendCancel := context.WithTimeout(ctx, utils.SenderTimeout)

	listener, err := server.NewListener(s.cfg.Port, s.tlsConf)
	if err != nil {
		sendCancel()
		return "", fmt.Errorf("listen: %w", err)
	}

	mDNSPayload, err := json.Marshal(session.Summary())
	if err != nil {
		_ = listener.Shutdown()
		sendCancel()
		return "", fmt.Errorf("marshal payload: %w", err)
	}

	mDNSServer, err := server.NewMDNS(listener, s.cfg.DeviceName, []string{string(mDNSPayload)})
	if err != nil {
		_ = listener.Shutdown()
		sendCancel()
		return "", fmt.Errorf("mdns: %w", err)
	}

	// Peer и PeerHandler создаются на каждую раздачу — иначе Started()
	// закрывался бы один раз навсегда, а WaitGroup оставался в 0
	// после первой Done, и повторный Send завершал бы shutdown до
	// того как приёмник успеет Ack.
	peer := utils.NewPeer()
	peerHandler := handler.NewPeerHandler(peer)

	httpServer := server.NewHTTP(peerHandler, s.fileHandler)

	go func() {
		if err := httpServer.Start(listener); err != nil {
			slog.Error("http3 server", "err", err)
			sendCancel()
		}
	}()

	s.fileService.Share(session)

	cancelled := &atomic.Bool{}
	cancelOnce := &sync.Once{}
	doCancel := func() {
		cancelOnce.Do(func() {
			cancelled.Store(true)
			_ = mDNSServer.Shutdown()
			_ = httpServer.ForceClose()
			_ = listener.Shutdown()
			sendCancel()
		})
	}

	shortID := s.register(session, doCancel)

	allDoneCh := make(chan struct{})
	go func() {
		select {
		case <-peer.Started():
		case <-sendCtx.Done():
			return
		}
		waitCh := make(chan struct{})
		go func() {
			peer.WaitAll()
			close(waitCh)
		}()
		select {
		case <-waitCh:
			close(allDoneCh)
		case <-sendCtx.Done():
		}
	}()

	started := time.Now()
	go func() {
		select {
		case <-sendCtx.Done():
		case <-allDoneCh:
		}
		_ = mDNSServer.Shutdown()
		s.fileService.Remove(session.SessionID)
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if cancelled.Load() {
			_ = httpServer.ForceClose()
		} else {
			_ = httpServer.Close(shutdownCtx)
		}
		_ = listener.Shutdown()
		bytesOut, _ := s.snapshotBytes(shortID)
		s.unregister(shortID)

		if s.history != nil {
			status := "ok"
			if cancelled.Load() {
				status = "cancelled"
			}
			path := ""
			if len(session.Items) > 0 {
				path = filepath.Dir(session.Items[0].Path)
			}
			s.history.Append(HistoryEntry{
				ID:        shortID,
				Direction: DirOut,
				Peer:      "",
				Name:      session.Name,
				Items:     len(session.Items),
				Bytes:     bytesOut,
				Status:    status,
				Path:      path,
				StartedAt: started,
			})
		}
	}()

	return shortID, nil
}

func (s *Sender) snapshotBytes(id string) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.active[id]
	if !ok || a.Progress == nil {
		return 0, false
	}
	return a.Progress.Snapshot().Done, true
}

func (s *Sender) register(session *dto.ShareSession, cancel func()) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	base := session.SessionID
	if len(base) > 8 {
		base = base[:8]
	}
	id := base
	for n := 1; ; n++ {
		if _, exists := s.active[id]; !exists {
			break
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}

	// total = сумма размеров файлов; если хоть один item — папка,
	// total неизвестен (архив может весить больше/меньше суммы файлов).
	total := int64(0)
	hasDir := false
	for _, it := range session.Items {
		if it.Type == dto.ItemDir {
			hasDir = true
			break
		}
		total += it.Size
	}
	if hasDir {
		total = -1
	}
	prog := utils.NewProgress(fmt.Sprintf("[%s] %s", id, session.Name), total)
	prog.Start()

	s.active[id] = &ActiveSend{ID: id, Session: session, Progress: prog, cancel: cancel}
	return id
}

func (s *Sender) unregister(id string) {
	s.mu.Lock()
	a, ok := s.active[id]
	delete(s.active, id)
	s.mu.Unlock()
	if ok && a.Progress != nil {
		a.Progress.Stop()
	}
}

// GetSessionProgress: по full SessionID возвращает Progress активной
// раздачи (или nil). Используется FileHandler для сквозного счётчика.
func (s *Sender) GetSessionProgress(sessionID string) *utils.Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.active {
		if a.Session.SessionID == sessionID {
			return a.Progress
		}
	}
	return nil
}

func (s *Sender) List() []*ActiveSend {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]*ActiveSend, 0, len(s.active))
	for _, a := range s.active {
		out = append(out, a)
	}
	return out
}

// HasSession возвращает true если full-sessionID принадлежит нашей
// активной раздаче — используется приёмником для игнора mDNS-loopback.
func (s *Sender) HasSession(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.active {
		if a.Session.SessionID == sessionID {
			return true
		}
	}
	return false
}

func (s *Sender) Cancel(idOrPrefix string) (string, bool) {
	s.mu.Lock()
	if a, ok := s.active[idOrPrefix]; ok {
		s.mu.Unlock()
		a.cancel()
		return a.ID, true
	}
	var match *ActiveSend
	for id, a := range s.active {
		if strings.HasPrefix(id, idOrPrefix) {
			if match != nil {
				s.mu.Unlock()
				return "", false
			}
			match = a
		}
	}
	s.mu.Unlock()
	if match == nil {
		return "", false
	}
	match.cancel()
	return match.ID, true
}
