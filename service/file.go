package service

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type FileService struct {
}

func NewFileService() *FileService {
	return &FileService{}
}

func (fs *FileService) Save(fileName string, content []byte) {
	savePath := filepath.Join("./download", fileName)
	outFile, err := os.Create(savePath)

	if err != nil {
		fmt.Errorf("failed to create file: %w", err)
	}

	defer func() { _ = outFile.Close() }()

	_, err = io.Copy(outFile, bytes.NewReader(content))

	if err != nil {
		fmt.Errorf("failed to save file: %w", err)
	}
}
