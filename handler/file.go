package handler

import (
	"context"
	"encoding/json"
	"errors"
	"ldrop/dto"
	"ldrop/service"
	"ldrop/utils"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// contextWithOptionalTimeout wraps ctx with a deadline, unless ctx
// already has an earlier one.
func contextWithOptionalTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return ctx, func() {}
	}
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < d {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

type FileHandler struct {
	fileService    *service.FileService
	progressLookup func(sessionID string) *utils.Progress
}

func NewFileHandler(fileService *service.FileService) *FileHandler {
	return &FileHandler{fileService: fileService}
}

func (h *FileHandler) SetProgressLookup(fn func(sessionID string) *utils.Progress) {
	h.progressLookup = fn
}

func (h *FileHandler) wrapWriter(w http.ResponseWriter, sessionID string) http.ResponseWriter {
	if h.progressLookup == nil {
		return w
	}
	prog := h.progressLookup(sessionID)
	if prog == nil {
		return w
	}
	return &countingWriter{ResponseWriter: w, add: prog.Add}
}

type countingWriter struct {
	http.ResponseWriter
	add func(int64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	if n > 0 {
		c.add(int64(n))
	}
	return n, err
}

func (h *FileHandler) HandleManifest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		http.Error(w, "session_id is required", http.StatusBadRequest)
		return
	}

	// Wait briefly for background hashing to finish so the manifest
	// carries sha256 for every file. Falls back to partial data on timeout.
	ctx, cancel := contextWithOptionalTimeout(r.Context(), utils.ManifestWaitTimeout)
	defer cancel()

	session, ok := h.fileService.ManifestSnapshot(ctx, sessionID)
	if !ok {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(session)
}

// HandleChecksum serves the sha256 of a file item. Blocks on the
// background hasher up to ManifestWaitTimeout.
func (h *FileHandler) HandleChecksum(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sessionID := r.URL.Query().Get("session_id")
	itemID := r.URL.Query().Get("item_id")
	if sessionID == "" || itemID == "" {
		http.Error(w, "session_id and item_id are required", http.StatusBadRequest)
		return
	}

	ctx, cancel := contextWithOptionalTimeout(r.Context(), utils.ManifestWaitTimeout)
	defer cancel()

	sum, ok := h.fileService.Checksum(ctx, sessionID, itemID)
	if !ok {
		http.Error(w, "unknown item or hash not ready", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"sha256": sum})
}

func (h *FileHandler) HandleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	sessionID := r.URL.Query().Get("session_id")
	itemID := r.URL.Query().Get("item_id")
	if sessionID == "" || itemID == "" {
		http.Error(w, "session_id and item_id are required", http.StatusBadRequest)
		return
	}

	item, ok := h.fileService.GetItem(sessionID, itemID)
	if !ok {
		http.Error(w, "unknown item", http.StatusNotFound)
		return
	}
	if item.Type != dto.ItemFile {
		http.Error(w, "item is not a file", http.StatusBadRequest)
		return
	}

	file, err := os.Open(item.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}
		http.Error(w, "open file: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		http.Error(w, "stat file: "+err.Error(), http.StatusInternalServerError)
		return
	}

	fileName := filepath.Base(item.Name)
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": fileName})
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", "application/octet-stream")

	// ServeContent handles Range (including rejecting malformed ranges with
	// 416), If-Modified-Since, and HEAD. The countingWriter wrapper below
	// feeds the progress tracker.
	counted := h.wrapWriter(w, sessionID)
	http.ServeContent(counted, r, fileName, info.ModTime(), file)
}

func (h *FileHandler) HandleArchive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	sessionID := r.URL.Query().Get("session_id")
	itemID := r.URL.Query().Get("item_id")
	if sessionID == "" || itemID == "" {
		http.Error(w, "session_id and item_id are required", http.StatusBadRequest)
		return
	}

	item, ok := h.fileService.GetItem(sessionID, itemID)
	if !ok {
		http.Error(w, "unknown item", http.StatusNotFound)
		return
	}
	if item.Type != dto.ItemDir {
		http.Error(w, "item is not a directory", http.StatusBadRequest)
		return
	}

	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": item.Name + ".tar.lz4"})
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", "application/octet-stream")

	counted := h.wrapWriter(w, sessionID)
	// Propagate the request context so a disconnected or cancelled client
	// stops the walk promptly instead of running it to completion.
	ctx := r.Context()
	if err := h.fileService.WriteDirArchive(ctx, item.Path, counted); err != nil {
		if ctx.Err() == nil {
			slog.Error("archive stream", "err", err)
		}
		return
	}
}
