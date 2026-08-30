package handler

import (
	"fmt"
	"io"
	"ldrop/service"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type FileHandler struct {
	fileService *service.FileService
}

func NewFileHandler(fileService *service.FileService) *FileHandler {
	return &FileHandler{fileService: fileService}
}

func (h *FileHandler) HandleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	fileID := r.URL.Query().Get("file_id")

	if fileID == "" {
		http.Error(w, "file_id is required", http.StatusBadRequest)
		return
	}

	shareFile, ok := h.fileService.Get(fileID)
	if !ok {
		http.Error(w, "unknown file", http.StatusNotFound)
		return
	}

	filePath := shareFile.GetFilePath()
	fileName := filepath.Base(shareFile.FileName)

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

	// Проверяем наличие заголовка Range
	rangeHeader := r.Header.Get("Range")
	if rangeHeader != "" {
		// Парсим Range заголовок
		byteRange, err := parseRangeHeader(rangeHeader, fileSize)
		if err != nil {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", fileSize))
			http.Error(w, "Invalid range", http.StatusRequestedRangeNotSatisfiable)
			return
		}

		start := byteRange.start
		end := byteRange.end

		// Проверяем валидность диапазона
		if start > fileSize || end > fileSize || start > end {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", fileSize))
			http.Error(w, "Range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
			return
		}

		// Устанавливаем заголовки для частичного контента
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, fileSize))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", end-start+1))
		w.Header().Set("Content-Disposition", disposition)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Accept-Ranges", "bytes")
		w.WriteHeader(http.StatusPartialContent)

		// Копируем только запрошенный диапазон
		_, err = file.Seek(start, 0)
		if err != nil {
			http.Error(w, "Error seeking file: "+err.Error(), http.StatusInternalServerError)
			return
		}

		if _, err := io.CopyN(w, file, end-start+1); err != nil && err != io.EOF {
			return
		}
		return
	}

	// Обычная загрузка всего файла
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", fileSize))
	w.Header().Set("Accept-Ranges", "bytes")

	http.ServeFile(w, r, filePath)
}

// Структура для хранения диапазона байт
type byteRange struct {
	start int64
	end   int64
}

// Парсер заголовка Range
func parseRangeHeader(rangeHeader string, fileSize int64) (byteRange, error) {
	// Ожидаем формат: bytes=start-end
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
		// Если end не указан, используем конец файла
		end = fileSize - 1
	}

	// Если start не указан (формат: bytes=-N), это означает последние N байт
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
