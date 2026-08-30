package handler

import (
	"fmt"
	"io"
	"ldrop/service"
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
	fileName := r.URL.Query().Get("file_name")
	filePath := r.URL.Query().Get("file_path")

	if fileName == "" || filePath == "" {
		http.Error(w, "File parameter is required", http.StatusBadRequest)
		return
	}

	if !h.fileService.Contains(fileName) {
		http.Error(w, "File didnt send", http.StatusBadRequest)
		return
	}

	filePath = filepath.Join(filePath, fileName)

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
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Accept-Ranges", "bytes")
		w.WriteHeader(http.StatusPartialContent)

		// Копируем только запрошенный диапазон
		_, err = file.Seek(start, 0)
		if err != nil {
			http.Error(w, "Error seeking file: "+err.Error(), http.StatusInternalServerError)
			return
		}

		buf := make([]byte, 32*1024) // 32KB буфер
		remaining := end - start + 1
		for remaining > 0 {
			readSize := int64(len(buf))
			if readSize > remaining {
				readSize = remaining
			}
			n, err := file.Read(buf[:readSize])
			if err != nil && err != io.EOF {
				http.Error(w, "Error reading file: "+err.Error(), http.StatusInternalServerError)
				return
			}
			if n == 0 {
				break
			}
			w.Write(buf[:n])
			remaining -= int64(n)
		}
		return
	}

	// Обычная загрузка всего файла
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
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
