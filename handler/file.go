package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"ldrop/dto"
	"ldrop/service"
	"ldrop/utils"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type FileHandler struct {
	fileService    *service.FileService
	progressLookup func(sessionID string) *utils.Progress
}

func NewFileHandler(fileService *service.FileService) *FileHandler {
	return &FileHandler{fileService: fileService}
}

// SetProgressLookup подключает hook — по session_id возвращает Progress
// раздачи, куда FileHandler инкрементирует байты по мере отдачи.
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

	session, ok := h.fileService.GetSession(sessionID)
	if !ok {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(session)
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

	w = h.wrapWriter(w, sessionID)

	filePath := item.Path
	fileName := filepath.Base(item.Name)

	fileInfo, err := os.Stat(filePath)
	if os.IsNotExist(err) {
		http.Error(w, fmt.Sprintf("File not found: %s", fileName), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Error getting file info: "+err.Error(), http.StatusInternalServerError)
		return
	}

	file, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "Error opening file: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer file.Close()

	fileSize := fileInfo.Size()
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": fileName})

	rangeHeader := r.Header.Get("Range")
	if rangeHeader != "" {
		byteRange, err := parseRangeHeader(rangeHeader, fileSize)
		if err != nil {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", fileSize))
			http.Error(w, "Invalid range", http.StatusRequestedRangeNotSatisfiable)
			return
		}

		start := byteRange.start
		end := byteRange.end

		if start > fileSize || end > fileSize || start > end {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", fileSize))
			http.Error(w, "Range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
			return
		}

		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, fileSize))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", end-start+1))
		w.Header().Set("Content-Disposition", disposition)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Accept-Ranges", "bytes")
		w.WriteHeader(http.StatusPartialContent)

		if _, err := file.Seek(start, 0); err != nil {
			return
		}
		if _, err := io.CopyN(w, file, end-start+1); err != nil && err != io.EOF {
			return
		}
		return
	}

	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", fileSize))
	w.Header().Set("Accept-Ranges", "bytes")

	http.ServeFile(w, r, filePath)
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

	w = h.wrapWriter(w, sessionID)

	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": item.Name + ".tar.lz4"})
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", "application/octet-stream")

	if err := h.fileService.WriteDirArchive(item.Path, w); err != nil {
		slog.Error("archive stream", "err", err)
		return
	}
}

type byteRange struct {
	start int64
	end   int64
}

func parseRangeHeader(rangeHeader string, fileSize int64) (byteRange, error) {
	if !strings.HasPrefix(rangeHeader, "bytes=") {
		return byteRange{}, fmt.Errorf("invalid range format")
	}

	rangeStr := strings.TrimPrefix(rangeHeader, "bytes=")
	parts := strings.Split(rangeStr, "-")
	if len(parts) != 2 {
		return byteRange{}, fmt.Errorf("invalid range format")
	}

	var start, end int64
	var err error

	if parts[0] != "" {
		start, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return byteRange{}, fmt.Errorf("invalid start range")
		}
	}

	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return byteRange{}, fmt.Errorf("invalid end range")
		}
	} else {
		end = fileSize - 1
	}

	if parts[0] == "" && parts[1] != "" {
		count := end
		start = fileSize - count
		end = fileSize - 1
		if start < 0 {
			start = 0
		}
	}

	return byteRange{start: start, end: end}, nil
}
