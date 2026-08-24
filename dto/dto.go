package dto

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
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

func NewShareFileDtoFromEntry(entryInfo string) *ShareFileDto {
	shareFile := &ShareFileDto{}

	var cleanInfo string

	if len(entryInfo) > 0 && entryInfo[0] == '"' {
		unquoted, err := strconv.Unquote(entryInfo)
		if err == nil {
			cleanInfo = unquoted
		} else {
			cleanInfo = strings.ReplaceAll(entryInfo, "\\", "")
		}
	} else {
		cleanInfo = strings.ReplaceAll(entryInfo, "\\", "")
	}

	_ = json.Unmarshal([]byte(cleanInfo), shareFile)

	return shareFile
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
