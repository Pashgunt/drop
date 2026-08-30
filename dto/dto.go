package dto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type ItemType string

const (
	ItemFile ItemType = "file"
	ItemDir  ItemType = "dir"
)

type FileRangeChunk struct {
	Start   int64
	Content []byte
}

type PeerRequest struct {
	Name string `json:"name"`
}

type SessionSummary struct {
	SessionID string `json:"session_id"`
	Name      string `json:"name"`
	Count     int    `json:"count"`
}

type ShareItem struct {
	ItemID string   `json:"item_id"`
	Name   string   `json:"name"`
	Type   ItemType `json:"type"`
	Size   int64    `json:"size"`
	Sha256 string   `json:"sha256,omitempty"` // hex, только для файлов
	Path   string   `json:"-"`
}

type ShareSession struct {
	SessionID string       `json:"session_id"`
	Name      string       `json:"name"`
	Items     []*ShareItem `json:"items"`
}

func (s *ShareSession) Summary() SessionSummary {
	return SessionSummary{
		SessionID: s.SessionID,
		Name:      s.Name,
		Count:     len(s.Items),
	}
}

func NewSessionSummaryFromEntry(entryInfo string) (*SessionSummary, error) {
	// TXT-payload от разных mDNS-респондеров приходит в разном виде:
	// (1) как есть — валидный JSON;
	// (2) целиком в кавычках — snимаем strconv.Unquote;
	// (3) внутренние \" / \\ (macOS mdnsd так делает при пересылке) —
	//     оборачиваем и всё равно unquote.
	for _, candidate := range unquoteCandidates(entryInfo) {
		sum := &SessionSummary{}
		if err := json.Unmarshal([]byte(candidate), sum); err == nil {
			if sum.SessionID == "" {
				return nil, fmt.Errorf("mDNS payload has no session_id")
			}
			return sum, nil
		}
	}
	return nil, fmt.Errorf("parse mDNS payload: unrecognized format: %q", entryInfo)
}

func unquoteCandidates(s string) []string {
	out := []string{s}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			out = append(out, u)
		}
	}
	if strings.Contains(s, `\`) {
		if u, err := strconv.Unquote(`"` + s + `"`); err == nil {
			out = append(out, u)
		}
	}
	return out
}

func NewShareSession(paths []string) (*ShareSession, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("no paths provided")
	}

	sessionID, err := randomID()
	if err != nil {
		return nil, fmt.Errorf("gen session id: %w", err)
	}

	session := &ShareSession{
		SessionID: sessionID,
		Items:     make([]*ShareItem, 0, len(paths)),
	}

	for _, p := range paths {
		item, err := newShareItem(p)
		if err != nil {
			return nil, err
		}
		session.Items = append(session.Items, item)
	}

	if len(session.Items) == 1 {
		session.Name = session.Items[0].Name
	} else {
		session.Name = fmt.Sprintf("%d items", len(session.Items))
	}

	return session, nil
}

func newShareItem(path string) (*ShareItem, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve abs path: %w", err)
	}

	stat, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", abs, err)
	}

	id, err := randomID()
	if err != nil {
		return nil, fmt.Errorf("gen item id: %w", err)
	}

	item := &ShareItem{
		ItemID: id,
		Name:   filepath.Base(abs),
		Path:   abs,
	}

	if stat.IsDir() {
		item.Type = ItemDir
		item.Size = -1
	} else {
		item.Type = ItemFile
		item.Size = stat.Size()
		sum, err := fileSha256(abs)
		if err != nil {
			return nil, fmt.Errorf("sha256 %s: %w", abs, err)
		}
		item.Sha256 = sum
	}

	return item, nil
}

func fileSha256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
