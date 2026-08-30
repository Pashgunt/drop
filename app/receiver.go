package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"ldrop/client"
	"ldrop/config"
	"ldrop/dto"
	"ldrop/service"
	"ldrop/utils"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/mdns"
)

type Receiver struct {
	client        *client.HTTP
	dedup         *utils.Set
	ctx           context.Context
	ctxCancelFunc context.CancelFunc
	fileService   *service.FileService
	offers        *OfferManager
	known         *utils.KnownHosts
	peers         *PeerTracker
	history       *History
	cfg           *config.Config
	isSelf        func(sessionID string) bool
}

func NewReceiver(
	ctx context.Context,
	client *client.HTTP,
	fileService *service.FileService,
	offers *OfferManager,
	known *utils.KnownHosts,
	peers *PeerTracker,
	history *History,
	cfg *config.Config,
	isSelf func(sessionID string) bool,
) *Receiver {
	ctxReceiver, cancelReceiver := context.WithCancel(ctx)

	if isSelf == nil {
		isSelf = func(string) bool { return false }
	}

	return &Receiver{
		client:        client,
		dedup:         utils.NewSet(),
		ctx:           ctxReceiver,
		ctxCancelFunc: cancelReceiver,
		fileService:   fileService,
		offers:        offers,
		known:         known,
		peers:         peers,
		history:       history,
		cfg:           cfg,
		isSelf:        isSelf,
	}
}

func (r *Receiver) Listen() {
	rawCh := make(chan *mdns.ServiceEntry, 100)
	newTransferCh := make(chan *mdns.ServiceEntry, 10)

	go func() {
		for entry := range rawCh {
			if !strings.Contains(entry.Name, utils.Service) {
				continue
			}
			summary, err := dto.NewSessionSummaryFromEntry(entry.Info)
			if err != nil {
				continue
			}

			// Track ALL ldrop entries as peers (including our own), so users
			// can see who's around even before anyone shares.
			if r.peers != nil {
				name := senderName(entry)
				r.peers.See(name, entry.Host, entry.Port)
			}

			if r.isSelf(summary.SessionID) {
				continue
			}

			key := entry.Name + entry.Host + strconv.Itoa(entry.Port)
			if !r.dedup.Add(key) {
				continue
			}

			select {
			case newTransferCh <- entry:
				slog.Info("new share", "key", key)
			case <-r.ctx.Done():
				return
			}
		}
	}()

	go func() {
		for entry := range newTransferCh {
			go r.handleTransfer(entry)
		}
	}()

	ticker := time.NewTicker(utils.QueryInterval)
	defer ticker.Stop()

	mDNSClient := client.NewMDNS(rawCh)

	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			mDNSClient.Query(r.ctx)
		}
	}
}

func (r *Receiver) handleTransfer(entry *mdns.ServiceEntry) {
	started := time.Now()
	if err := r.client.DoWithRetry(r.ctx, entry, r.client.Ack, utils.RetryCount); err != nil {
		slog.Error("ack failed", "err", err)
		return
	}

	summary, err := dto.NewSessionSummaryFromEntry(entry.Info)
	if err != nil {
		slog.Error("parse mDNS summary", "err", err)
		return
	}

	session, err := r.client.Manifest(r.ctx, entry, summary.SessionID)
	if err != nil {
		slog.Error("manifest", "err", err)
		return
	}

	fp := r.client.Fingerprint(entry)
	from := senderName(entry)
	trust := ""
	if r.known != nil {
		trust = r.known.Trust(from, fp)
	}
	offer := r.offers.Add(session, entry, from, fp, trust)
	logOffer(offer)

	// Optional OS notification for a new offer.
	if r.cfg != nil && r.cfg.Notify {
		utils.Notify(
			fmt.Sprintf("ldrop: offer from %s", from),
			fmt.Sprintf("%s (%d items)", session.Name, len(session.Items)),
		)
	}

	// Auto-decision based on config.
	switch {
	case r.cfg != nil && r.cfg.StrictTOFU && trust == "changed":
		if offer.Decide(false) {
			slog.Warn("auto-rejected: fingerprint changed", "id", offer.ID, "peer", from)
		}
	case r.cfg != nil && r.cfg.AutoAcceptKnown && trust == "known":
		if offer.Decide(true) {
			slog.Info("auto-accepted: known peer", "id", offer.ID, "peer", from)
		}
	}

	accepted, err := offer.Wait(r.ctx)
	r.offers.Remove(offer.ID)
	if err != nil {
		r.appendHistory(offer, from, "cancelled", "", started)
		return
	}

	if !accepted {
		slog.Info("rejected", "id", offer.ID)
		if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
			slog.Error("done failed", "err", err)
		}
		r.appendHistory(offer, from, "rejected", "", started)
		return
	}

	// TOFU: persist fingerprint on new or changed.
	if r.known != nil && fp != "" && (trust == "" || trust == "changed") {
		if err := r.known.Set(from, fp); err != nil {
			slog.Warn("save known host", "err", err)
		}
	}

	transferCtx, transferCancel := context.WithCancel(r.ctx)
	r.offers.StartActive(offer.ID, session, transferCancel)
	defer func() {
		r.offers.EndActive(offer.ID)
		transferCancel()
	}()

	slog.Info("downloading", "id", offer.ID, "name", session.Name, "items", len(session.Items))

	for i, item := range session.Items {
		r.offers.SetCurrentItem(offer.ID, item.Name, i+1)
		if err := r.downloadItem(transferCtx, entry, session.SessionID, offer.ID, item); err != nil {
			status := "failed"
			if errors.Is(err, context.Canceled) || errors.Is(transferCtx.Err(), context.Canceled) {
				status = "cancelled"
				slog.Info("cancelled", "id", offer.ID)
			} else {
				slog.Error("error", "id", offer.ID, "err", err)
			}
			if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
				slog.Error("done failed", "err", err)
			}
			r.appendHistory(offer, from, status, r.fileService.DownloadDir(), started)
			return
		}
	}

	if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
		slog.Error("done failed", "err", err)
		r.appendHistory(offer, from, "failed", r.fileService.DownloadDir(), started)
		return
	}
	slog.Info("done", "id", offer.ID)
	r.appendHistory(offer, from, "ok", r.fileService.DownloadDir(), started)
}

func (r *Receiver) appendHistory(offer *Offer, from, status, path string, started time.Time) {
	if r.history == nil {
		return
	}
	bytes := int64(0)
	if a := offer; a != nil && a.Session != nil {
		for _, it := range a.Session.Items {
			if it.Size > 0 {
				bytes += it.Size
			}
		}
	}
	r.history.Append(HistoryEntry{
		ID:        offer.ID,
		Direction: DirIn,
		Peer:      from,
		Name:      offer.Session.Name,
		Items:     len(offer.Session.Items),
		Bytes:     bytes,
		Status:    status,
		Path:      path,
		StartedAt: started,
		EndedAt:   time.Now(),
	})
}

func (r *Receiver) downloadItem(ctx context.Context, entry *mdns.ServiceEntry, sessionID, offerID string, item *dto.ShareItem) error {
	switch item.Type {
	case dto.ItemFile:
		return r.downloadFile(ctx, entry, sessionID, offerID, item)
	case dto.ItemDir:
		return r.downloadDir(ctx, entry, sessionID, offerID, item)
	default:
		return fmt.Errorf("unknown item type: %s", item.Type)
	}
}

func (r *Receiver) downloadFile(ctx context.Context, entry *mdns.ServiceEntry, sessionID, offerID string, item *dto.ShareItem) error {
	prog := utils.NewProgress(fmt.Sprintf("[%s] %s", offerID, item.Name), item.Size)
	r.offers.SetProgress(offerID, prog)
	prog.Start()
	defer prog.Stop()

	finalPath := filepath.Join(r.fileService.DownloadDir(), filepath.Clean(item.Name))
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o755); err != nil {
		return fmt.Errorf("create parent dir: %w", err)
	}
	partPath := finalPath + ".part"
	metaPath := finalPath + ".part.meta"

	startAt := resumeOffset(partPath, metaPath, item)
	if startAt == 0 {
		_ = os.Remove(partPath)
		if err := writePartMeta(metaPath, item); err != nil {
			return fmt.Errorf("write meta: %w", err)
		}
	} else {
		slog.Info("resuming", "item", item.Name, "from", startAt, "total", item.Size)
	}

	out, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open part: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = out.Close()
		}
	}()

	var hasher hash.Hash
	if item.Sha256 != "" {
		hasher = sha256.New()
		if startAt > 0 {
			if err := seedHasher(hasher, partPath, startAt); err != nil {
				return fmt.Errorf("seed hasher: %w", err)
			}
		}
	}
	prog.Add(startAt)

	var body io.ReadCloser
	err = r.client.DoWithRetry(ctx, entry, func(e *mdns.ServiceEntry) error {
		b, err := r.client.Download(ctx, e, sessionID, item.ItemID, startAt)
		if err != nil {
			return err
		}
		body = b
		return nil
	}, utils.RetryCount)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()

	src := prog.Reader(body)
	if hasher != nil {
		src = io.TeeReader(src, hasher)
	}
	if _, err := io.Copy(out, src); err != nil {
		return fmt.Errorf("write part: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close part: %w", err)
	}
	closed = true

	if hasher != nil {
		got := hex.EncodeToString(hasher.Sum(nil))
		if got != item.Sha256 {
			_ = os.Remove(partPath)
			_ = os.Remove(metaPath)
			return fmt.Errorf("sha256 mismatch: got %s, want %s", got, item.Sha256)
		}
	}

	if err := os.Rename(partPath, finalPath); err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	_ = os.Remove(metaPath)
	slog.Debug("saved", "item", item.Name)
	return nil
}

func (r *Receiver) downloadDir(ctx context.Context, entry *mdns.ServiceEntry, sessionID, offerID string, item *dto.ShareItem) error {
	prog := utils.NewProgress(fmt.Sprintf("[%s] %s", offerID, item.Name), -1)
	r.offers.SetProgress(offerID, prog)
	prog.Start()
	defer prog.Stop()

	body, err := r.client.DownloadArchive(ctx, entry, sessionID, item.ItemID)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()

	return r.fileService.ExtractDirArchive(item.Name, prog.Reader(body))
}

type partMeta struct {
	Sha256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func resumeOffset(partPath, metaPath string, item *dto.ShareItem) int64 {
	if item.Sha256 == "" {
		return 0
	}
	metaRaw, err := os.ReadFile(metaPath)
	if err != nil {
		return 0
	}
	m := &partMeta{}
	if err := json.Unmarshal(metaRaw, m); err != nil {
		return 0
	}
	if m.Sha256 != item.Sha256 || m.Size != item.Size {
		return 0
	}
	info, err := os.Stat(partPath)
	if err != nil {
		return 0
	}
	if info.Size() >= item.Size {
		return 0
	}
	return info.Size()
}

func writePartMeta(metaPath string, item *dto.ShareItem) error {
	if item.Sha256 == "" {
		return nil
	}
	b, err := json.Marshal(&partMeta{Sha256: item.Sha256, Size: item.Size})
	if err != nil {
		return err
	}
	return os.WriteFile(metaPath, b, 0o644)
}

func seedHasher(h hash.Hash, partPath string, upTo int64) error {
	f, err := os.Open(partPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.CopyN(h, f, upTo)
	return err
}

func senderName(entry *mdns.ServiceEntry) string {
	name := entry.Name
	if i := strings.Index(name, "."); i > 0 {
		name = name[:i]
	}
	if i := strings.LastIndex(name, "-"); i > 0 {
		name = name[:i]
	}
	if name == "" {
		return entry.Host
	}
	return name
}

func logOffer(o *Offer) {
	slog.Info("offer",
		"id", o.ID, "from", o.From, "name", o.Session.Name,
		"items", len(o.Session.Items),
	)
	for _, it := range o.Session.Items {
		if it.Type == dto.ItemDir {
			slog.Debug("  offer item", "name", it.Name, "type", "dir")
		} else {
			slog.Debug("  offer item", "name", it.Name, "size", it.Size)
		}
	}
}

func (r *Receiver) Close() {
	r.ctxCancelFunc()
}
