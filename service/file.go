package service

import (
	"bytes"
	"fmt"
	"io"
	"ldrop/dto"
	"os"
	"path/filepath"
	"sync"
)

const downloadDir = "./download"

type FileService struct {
	mu     sync.RWMutex
	shared map[string]*dto.ShareFileDto
}

func NewFileService() *FileService {
	return &FileService{
		shared: make(map[string]*dto.ShareFileDto),
	}
}

func (fs *FileService) Save(fileName string, content []byte) error {
	if err := os.MkdirAll(downloadDir, 0o755); err != nil {
		return fmt.Errorf("create download dir: %w", err)
	}

	savePath := filepath.Join(downloadDir, filepath.Base(fileName))
	outFile, err := os.OpenFile(savePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)

	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}

	defer func() { _ = outFile.Close() }()

	if _, err := io.Copy(outFile, bytes.NewReader(content)); err != nil {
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
