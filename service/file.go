package service

import (
	"fmt"
	"io"
	"ldrop/dto"
	"os"
	"path/filepath"
	"sync"
)

type FileService struct {
	mu          sync.RWMutex
	shared      map[string]*dto.ShareFileDto
	downloadDir string
}

func NewFileService(downloadDir string) *FileService {
	return &FileService{
		shared:      make(map[string]*dto.ShareFileDto),
		downloadDir: downloadDir,
	}
}

// OpenSaveFile creates (or truncates) the destination file inside the
// configured download dir and returns it. Caller is responsible for closing.
func (fs *FileService) OpenSaveFile(fileName string) (*os.File, error) {
	if err := os.MkdirAll(fs.downloadDir, 0o755); err != nil {
		return nil, fmt.Errorf("create download dir: %w", err)
	}

	savePath := filepath.Join(fs.downloadDir, filepath.Base(fileName))

	f, err := os.OpenFile(savePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open file: %w", err)
	}

	return f, nil
}

// Save streams the reader into a file in the download dir.
func (fs *FileService) Save(fileName string, r io.Reader) error {
	out, err := fs.OpenSaveFile(fileName)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, r); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

func (fs *FileService) Share(file *dto.ShareFileDto) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	fs.shared[file.FileID] = file
}

func (fs *FileService) Get(fileID string) (*dto.ShareFileDto, bool) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	f, ok := fs.shared[fileID]

	return f, ok
}

func (fs *FileService) Remove(fileID string) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	delete(fs.shared, fileID)
}
