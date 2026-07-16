package dto

import (
	"os"
	"path/filepath"
	"strings"
)

type FileRangeChunk struct {
	Start   int
	Content []byte
}

type PeerRequest struct {
	Name string `json:"name"`
}

type ShareFileDto struct {
	FilePath string `json:"file_path"`
	FileName string `json:"file_name"`
	FileSize int    `json:"file_size"`
}

func NewShareFileDto(path string) *ShareFileDto {
	pathParts := strings.Split(path, string(filepath.Separator))
	stat, _ := os.Stat(path)

	return &ShareFileDto{
		FilePath: strings.Join(pathParts[:len(pathParts)-1], string(filepath.Separator)),
		FileName: pathParts[len(pathParts)-1],
		FileSize: int(stat.Size()),
	}
}

func (s *ShareFileDto) GetFilePath() string {
	return filepath.Join(filepath.Dir(s.FilePath), s.FileName)
}
