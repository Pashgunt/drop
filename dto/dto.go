package dto

import (
	"path/filepath"
	"strings"
)

type PeerRequest struct {
	Name string `json:"name"`
}

type ShareFileDto struct {
	FilePath string `json:"file_path"`
	FileName string `json:"file_name"`
}

func NewShareFileDto(path string) *ShareFileDto {
	pathParts := strings.Split(path, string(filepath.Separator))

	return &ShareFileDto{
		FilePath: strings.Join(pathParts[:len(pathParts)-1], string(filepath.Separator)),
		FileName: pathParts[len(pathParts)-1],
	}
}

func (s *ShareFileDto) GetFilePath() string {
	return filepath.Join(filepath.Dir(s.FilePath), s.FileName)
}
