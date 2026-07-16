package dto

import "path/filepath"

type PeerRequest struct {
	Name string `json:"name"`
}

type ShareFileDto struct {
	FilePath string
	FileName string
}

func (s *ShareFileDto) GetFilePath() string {
	return filepath.Join(filepath.Dir(s.FilePath), s.FileName)
}
