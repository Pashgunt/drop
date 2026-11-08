package service

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"ldrop/dto"
	"ldrop/utils"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pierrec/lz4/v4"
)

type sessionEntry struct {
	session   *dto.ShareSession
	hashes    map[string]string // itemID → sha256
	hashReady chan struct{}
	hashMu    sync.RWMutex
}

type FileService struct {
	mu          sync.RWMutex
	sessions    map[string]*sessionEntry
	downloadDir string
}

func NewFileService(downloadDir string) *FileService {
	return &FileService{
		sessions:    make(map[string]*sessionEntry),
		downloadDir: downloadDir,
	}
}

// Share registers a session and kicks off a background goroutine that
// computes sha256 for every file item. GetSession/GetItem return the
// session immediately; checksums must be fetched via Checksum, which
// blocks on the background hasher.
func (fs *FileService) Share(session *dto.ShareSession) {
	entry := &sessionEntry{
		session:   session,
		hashes:    make(map[string]string, len(session.Items)),
		hashReady: make(chan struct{}),
	}

	fs.mu.Lock()
	fs.sessions[session.SessionID] = entry
	fs.mu.Unlock()

	go fs.hashSession(entry)
}

func (fs *FileService) hashSession(e *sessionEntry) {
	defer close(e.hashReady)
	for _, item := range e.session.Items {
		if item.Type != dto.ItemFile || item.Path == "" {
			continue
		}
		sum, err := fileSha256(item.Path)
		if err != nil {
			slog.Warn("sha256 failed", "path", item.Path, "err", err)
			continue
		}
		e.hashMu.Lock()
		e.hashes[item.ItemID] = sum
		e.hashMu.Unlock()
	}
}

func (fs *FileService) getEntry(sessionID string) (*sessionEntry, bool) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()
	e, ok := fs.sessions[sessionID]
	return e, ok
}

func (fs *FileService) GetSession(sessionID string) (*dto.ShareSession, bool) {
	e, ok := fs.getEntry(sessionID)
	if !ok {
		return nil, false
	}
	return e.session, true
}

// ManifestSnapshot returns a copy of the session with every known file
// sha256 attached. If ctx expires before hashing completes, whatever
// checksums are already known are returned (possibly none).
func (fs *FileService) ManifestSnapshot(ctx context.Context, sessionID string) (*dto.ShareSession, bool) {
	e, ok := fs.getEntry(sessionID)
	if !ok {
		return nil, false
	}
	select {
	case <-e.hashReady:
	case <-ctx.Done():
	}
	return snapshotSession(e), true
}

// Checksum returns the sha256 of a file item, waiting for the background
// hasher to produce it. Returns ("", false) if the session or item is
// unknown, or if ctx is cancelled before the hash is ready.
func (fs *FileService) Checksum(ctx context.Context, sessionID, itemID string) (string, bool) {
	e, ok := fs.getEntry(sessionID)
	if !ok {
		return "", false
	}
	// If this item has no hash (e.g. it's a dir), waiting is pointless once
	// hashReady is closed.
	select {
	case <-e.hashReady:
	case <-ctx.Done():
		return "", false
	}
	e.hashMu.RLock()
	defer e.hashMu.RUnlock()
	h, ok := e.hashes[itemID]
	return h, ok
}

func snapshotSession(e *sessionEntry) *dto.ShareSession {
	out := &dto.ShareSession{
		SessionID: e.session.SessionID,
		Name:      e.session.Name,
		Items:     make([]*dto.ShareItem, len(e.session.Items)),
	}
	e.hashMu.RLock()
	for i, it := range e.session.Items {
		cp := *it
		if h := e.hashes[it.ItemID]; h != "" {
			cp.Sha256 = h
		}
		out.Items[i] = &cp
	}
	e.hashMu.RUnlock()
	return out
}

func (fs *FileService) GetItem(sessionID, itemID string) (*dto.ShareItem, bool) {
	s, ok := fs.GetSession(sessionID)
	if !ok {
		return nil, false
	}
	for _, it := range s.Items {
		if it.ItemID == itemID {
			return it, true
		}
	}
	return nil, false
}

func (fs *FileService) Remove(sessionID string) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	delete(fs.sessions, sessionID)
}

func (fs *FileService) DownloadDir() string {
	return fs.downloadDir
}

func (fs *FileService) OpenSaveFile(name string) (*os.File, error) {
	if err := os.MkdirAll(fs.downloadDir, 0o700); err != nil {
		return nil, fmt.Errorf("create download dir: %w", err)
	}

	savePath := filepath.Join(fs.downloadDir, utils.SafeRelPath(filepath.Clean(name)))
	if err := os.MkdirAll(filepath.Dir(savePath), 0o700); err != nil {
		return nil, fmt.Errorf("create parent dir: %w", err)
	}

	f, err := os.OpenFile(savePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open file: %w", err)
	}

	return f, nil
}

func (fs *FileService) Save(name string, r io.Reader) error {
	out, err := fs.OpenSaveFile(name)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, r); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

// WriteDirArchive streams dir as lz4-compressed tar. The walk honours
// ctx: cancellation aborts mid-tree instead of running to completion.
func (fs *FileService) WriteDirArchive(ctx context.Context, dir string, w io.Writer) error {
	lz4w := lz4.NewWriter(w)
	tw := tar.NewWriter(lz4w)

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}

		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)

		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}

		if !info.Mode().IsRegular() {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()

		if _, err := copyWithCtx(ctx, tw, f); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		_ = tw.Close()
		_ = lz4w.Close()
		return err
	}
	if err := tw.Close(); err != nil {
		_ = lz4w.Close()
		return err
	}
	return lz4w.Close()
}

// copyWithCtx behaves like io.Copy but checks ctx between reads.
func copyWithCtx(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	buf := make([]byte, 64*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := src.Read(buf)
		if n > 0 {
			nw, werr := dst.Write(buf[:n])
			total += int64(nw)
			if werr != nil {
				return total, werr
			}
			if nw != n {
				return total, io.ErrShortWrite
			}
		}
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}

func (fs *FileService) ExtractDirArchive(name string, r io.Reader) error {
	if err := os.MkdirAll(fs.downloadDir, 0o700); err != nil {
		return fmt.Errorf("create download dir: %w", err)
	}

	destDir := filepath.Join(fs.downloadDir, utils.SafeRelPath(filepath.Clean(name)))
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return fmt.Errorf("create dest dir: %w", err)
	}
	destPrefix := filepath.Clean(destDir) + string(os.PathSeparator)

	lz4r := lz4.NewReader(r)
	tr := tar.NewReader(lz4r)

	entries := 0
	var totalBytes int64

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar next: %w", err)
		}

		entries++
		if entries > utils.MaxArchiveEntries {
			return fmt.Errorf("archive has too many entries (> %d)", utils.MaxArchiveEntries)
		}

		cleanName := filepath.Clean(hdr.Name)
		if cleanName == "." || cleanName == "" {
			continue
		}
		if filepath.IsAbs(cleanName) || strings.HasPrefix(cleanName, "..") {
			return fmt.Errorf("unsafe archive entry: %s", hdr.Name)
		}

		safeName := utils.SafeRelPath(cleanName)
		target := filepath.Join(destDir, safeName)
		if target != filepath.Clean(destDir) && !strings.HasPrefix(target, destPrefix) {
			return fmt.Errorf("unsafe archive entry: %s", hdr.Name)
		}

		mode := os.FileMode(hdr.Mode) & os.ModePerm
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, mode|0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode|0o600)
			if err != nil {
				return err
			}
			// Cap each entry at the remaining byte budget. LimitReader +
			// a post-copy check catch both over-large entries and bombs.
			budget := utils.MaxArchiveBytes - totalBytes
			if budget <= 0 {
				_ = out.Close()
				return fmt.Errorf("archive exceeds size cap (> %d bytes)", utils.MaxArchiveBytes)
			}
			n, err := io.Copy(out, io.LimitReader(tr, budget+1))
			if err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
			if n > budget {
				return fmt.Errorf("archive exceeds size cap (> %d bytes)", utils.MaxArchiveBytes)
			}
			totalBytes += n
		default:
		}
	}
}

func fileSha256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
