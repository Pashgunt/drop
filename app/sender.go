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
	"sync"
	"sync/atomic"
	"time"
)

type ActiveSend struct {
	ID       string
	Session  *dto.ShareSession
	Progress *utils.Progress
	Peer     *utils.Peer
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

// sessionResources bundles the per-send transport objects so teardown
// can run in one place.
type sessionResources struct {
	listener   *server.Listener
	mDNSServer *server.MDNS
	httpServer *server.HTTP
	peer       *utils.Peer
}

func (s *Sender) Send(ctx context.Context, session *dto.ShareSession) (string, error) {
	sendCtx, sendCancel := context.WithCancel(ctx)

	res, err := s.openSession(session)
	if err != nil {
		sendCancel()
		return "", err
	}

	cancelled := &atomic.Bool{}
	cancelOnce := &sync.Once{}
	doCancel := func() {
		cancelOnce.Do(func() {
			cancelled.Store(true)
			_ = res.mDNSServer.Shutdown()
			_ = res.httpServer.ForceClose()
			_ = res.listener.Shutdown()
			sendCancel()
		})
	}

	go func() {
		if err := res.httpServer.Start(res.listener); err != nil {
			slog.Error("http3 server", "err", err)
			doCancel()
		}
	}()

	s.fileService.Share(session)
	shortID := s.register(session, res.peer, doCancel)

	allDoneCh := s.watchSessionLifecycle(sendCtx, shortID, res.peer, cancelled, doCancel)
	go s.watchIdle(sendCtx, shortID, res.peer, doCancel)
	go s.teardownOnDone(sendCtx, allDoneCh, session, shortID, res, cancelled, time.Now())

	return shortID, nil
}

// openSession sets up the listener, mDNS announcement and HTTP server
// for a single send. The caller owns teardown via the returned
// sessionResources.
func (s *Sender) openSession(session *dto.ShareSession) (*sessionResources, error) {
	listener, err := server.NewListener(s.cfg.Port, s.tlsConf)
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}

	mDNSPayload, err := json.Marshal(session.Summary())
	if err != nil {
		_ = listener.Shutdown()
		return nil, fmt.Errorf("marshal payload: %w", err)
	}

	mDNSServer, err := server.NewMDNS(listener, s.cfg.DeviceName, []string{string(mDNSPayload)})
	if err != nil {
		_ = listener.Shutdown()
		return nil, fmt.Errorf("mdns: %w", err)
	}

	peer := utils.NewPeer()
	peerHandler := handler.NewPeerHandler(peer)
	httpServer := server.NewHTTP(peerHandler, s.fileHandler)

	return &sessionResources{
		listener:   listener,
		mDNSServer: mDNSServer,
		httpServer: httpServer,
		peer:       peer,
	}, nil
}

// watchSessionLifecycle returns a channel that closes once every
// attached receiver has finished. It also enforces InitialPeerTimeout:
// if nobody attaches in that window, the session is cancelled.
func (s *Sender) watchSessionLifecycle(ctx context.Context, shortID string, peer *utils.Peer, cancelled *atomic.Bool, doCancel func()) <-chan struct{} {
	initialTimer := time.AfterFunc(utils.InitialPeerTimeout, func() {
		if !cancelled.Load() {
			slog.Warn("no receiver attached in time, aborting send", "id", shortID)
			doCancel()
		}
	})

	allDoneCh := make(chan struct{})
	go func() {
		select {
		case <-peer.Started():
			initialTimer.Stop()
		case <-ctx.Done():
			initialTimer.Stop()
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
		case <-ctx.Done():
		}
	}()
	return allDoneCh
}

// teardownOnDone waits for the send to finish or be cancelled, then
// shuts down transport, unregisters the session and appends a history
// entry.
func (s *Sender) teardownOnDone(ctx context.Context, allDoneCh <-chan struct{}, session *dto.ShareSession, shortID string, res *sessionResources, cancelled *atomic.Bool, started time.Time) {
	select {
	case <-ctx.Done():
	case <-allDoneCh:
	}

	_ = res.mDNSServer.Shutdown()
	s.fileService.Remove(session.SessionID)

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if cancelled.Load() {
		_ = res.httpServer.ForceClose()
	} else {
		_ = res.httpServer.Close(shutdownCtx)
	}
	_ = res.listener.Shutdown()

	bytesOut, _ := s.snapshotBytes(shortID)
	s.unregister(shortID)

	if s.history == nil {
		return
	}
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
		Name:      session.Name,
		Items:     len(session.Items),
		Bytes:     bytesOut,
		Status:    status,
		Path:      path,
		StartedAt: started,
	})
}

// watchIdle aborts the session if bytes stop flowing for IdleTimeout
// after at least one receiver has attached. Only observes progress;
// never writes to progress state.
func (s *Sender) watchIdle(ctx context.Context, id string, peer *utils.Peer, cancel func()) {
	select {
	case <-peer.Started():
	case <-ctx.Done():
		return
	}
	ticker := time.NewTicker(utils.IdleTimeout / 4)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			prog := s.getProgress(id)
			if prog == nil {
				continue
			}
			if time.Since(prog.LastMove()) > utils.IdleTimeout {
				slog.Warn("transfer idle, aborting", "id", id, "idle", utils.IdleTimeout)
				cancel()
				return
			}
		}
	}
}

func (s *Sender) getProgress(id string) *utils.Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, ok := s.active[id]; ok {
		return a.Progress
	}
	return nil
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

func (s *Sender) register(session *dto.ShareSession, peer *utils.Peer, cancel func()) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	base := session.SessionID
	if len(base) > 12 {
		base = base[:12]
	}
	id := base
	for n := 1; ; n++ {
		if _, exists := s.active[id]; !exists {
			break
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}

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

	s.active[id] = &ActiveSend{ID: id, Session: session, Progress: prog, Peer: peer, cancel: cancel}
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
	ids := make([]string, 0, len(s.active))
	for id := range s.active {
		ids = append(ids, id)
	}
	s.mu.Unlock()

	match, ok := utils.MatchByPrefix(idOrPrefix, func() []string { return ids })
	if !ok {
		return "", false
	}

	s.mu.Lock()
	a, found := s.active[match]
	s.mu.Unlock()
	if !found {
		return "", false
	}
	a.cancel()
	return a.ID, true
}
