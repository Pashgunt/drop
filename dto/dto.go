package dto

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

type FileRangeChunk struct {
	Start   int64
	Content []byte
}

type PeerRequest struct {
	Name string `json:"name"`
}

type ShareFileDto struct {
	FilePath string `json:"file_path"`
	FileName string `json:"file_name"`
	FileSize int64  `json:"file_size"`
}

func NewShareFileDtoFromEntry(entryInfo string) (*ShareFileDto, error) {
	cleanInfo := entryInfo
	if len(cleanInfo) > 0 && cleanInfo[0] == '"' {
		if unquoted, err := strconv.Unquote(cleanInfo); err == nil {
			cleanInfo = unquoted
		}
	}

	shareFile := &ShareFileDto{}
	if err := json.Unmarshal([]byte(cleanInfo), shareFile); err != nil {
		return nil, fmt.Errorf("parse mDNS payload: %w", err)
	}

	return shareFile, nil
}

func NewShareFileDto(path string) (*ShareFileDto, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve abs path: %w", err)
	}

	stat, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("stat file: %w", err)
	}

	if stat.IsDir() {
		return nil, fmt.Errorf("directories are not supported")
	}

	return &ShareFileDto{
		FilePath: filepath.Dir(absPath),
		FileName: filepath.Base(absPath),
		FileSize: stat.Size(),
	}, nil
}

func (s *ShareFileDto) GetFilePath() string {
	return filepath.Join(s.FilePath, s.FileName)
}
