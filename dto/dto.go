package dto

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

// SessionSummary — то, что лежит в TXT-записи mDNS. Держим компактно,
// весь список items ресивер получает отдельным HTTP-запросом.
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
	clean := entryInfo
	if len(clean) > 0 && clean[0] == '"' {
		if u, err := strconv.Unquote(clean); err == nil {
			clean = u
		}
	}

	sum := &SessionSummary{}
	if err := json.Unmarshal([]byte(clean), sum); err != nil {
		return nil, fmt.Errorf("parse mDNS payload: %w", err)
	}
	if sum.SessionID == "" {
		return nil, fmt.Errorf("mDNS payload has no session_id")
	}
	return sum, nil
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
	}

	return item, nil
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
