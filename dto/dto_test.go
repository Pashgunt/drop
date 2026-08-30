package dto

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestNewShareSession_File(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(p, []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := NewShareSession([]string{p})
	if err != nil {
		t.Fatalf("NewShareSession: %v", err)
	}
	// sha256("world")
	if s.Items[0].Sha256 != "486ea46224d1bb4fb680f34f7c9ad96a8f24ec88be73ea8e5a6c65260e9cb8a7" {
		t.Errorf("sha256 = %s", s.Items[0].Sha256)
	}
	if s.SessionID == "" || len(s.SessionID) < 8 {
		t.Fatalf("bad session id: %q", s.SessionID)
	}
	if len(s.Items) != 1 {
		t.Fatalf("want 1 item, got %d", len(s.Items))
	}
	it := s.Items[0]
	if it.Type != ItemFile {
		t.Errorf("type = %s, want file", it.Type)
	}
	if it.Size != 5 {
		t.Errorf("size = %d, want 5", it.Size)
	}
	if it.Name != "hello.txt" {
		t.Errorf("name = %s", it.Name)
	}
	if !filepath.IsAbs(it.Path) {
		t.Errorf("path not absolute: %s", it.Path)
	}
	if s.Name != "hello.txt" {
		t.Errorf("session name = %s, want hello.txt (single item)", s.Name)
	}
}

func TestNewShareSession_Dir(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "mypkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	s, err := NewShareSession([]string{sub})
	if err != nil {
		t.Fatal(err)
	}
	if s.Items[0].Type != ItemDir {
		t.Errorf("type = %s, want dir", s.Items[0].Type)
	}
	if s.Items[0].Size != -1 {
		t.Errorf("dir size = %d, want -1", s.Items[0].Size)
	}
	if s.Items[0].Sha256 != "" {
		t.Errorf("dir must not have sha256, got %q", s.Items[0].Sha256)
	}
}

func TestNewShareSession_Multiple(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	os.WriteFile(a, []byte("aa"), 0o644)
	os.WriteFile(b, []byte("bbb"), 0o644)

	s, err := NewShareSession([]string{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Items) != 2 {
		t.Fatalf("want 2, got %d", len(s.Items))
	}
	if s.Name != "2 items" {
		t.Errorf("name = %q", s.Name)
	}
	if s.Items[0].ItemID == s.Items[1].ItemID {
		t.Error("item IDs must be unique")
	}
}

func TestNewShareSession_Empty(t *testing.T) {
	if _, err := NewShareSession(nil); err == nil {
		t.Error("expected error for empty paths")
	}
}

func TestNewShareSession_Missing(t *testing.T) {
	if _, err := NewShareSession([]string{"/no/such/path/definitely"}); err == nil {
		t.Error("expected error for missing file")
	}
}

func TestSummary_Roundtrip(t *testing.T) {
	s := &ShareSession{
		SessionID: "abcdef1234567890",
		Name:      "test",
		Items:     []*ShareItem{{}, {}, {}},
	}
	sum := s.Summary()
	if sum.Count != 3 || sum.SessionID != s.SessionID || sum.Name != s.Name {
		t.Fatalf("summary mismatch: %+v", sum)
	}

	b, _ := json.Marshal(sum)
	got, err := NewSessionSummaryFromEntry(string(b))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got.SessionID != sum.SessionID || got.Count != sum.Count {
		t.Errorf("roundtrip mismatch: %+v vs %+v", got, sum)
	}
}

func TestNewSessionSummaryFromEntry_Quoted(t *testing.T) {
	sum := SessionSummary{SessionID: "abc", Name: "n", Count: 1}
	b, _ := json.Marshal(sum)
	quoted := strconv.Quote(string(b))
	got, err := NewSessionSummaryFromEntry(quoted)
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != "abc" {
		t.Errorf("session_id = %s", got.SessionID)
	}
}

func TestNewSessionSummaryFromEntry_NoID(t *testing.T) {
	if _, err := NewSessionSummaryFromEntry(`{"name":"x"}`); err == nil {
		t.Error("expected error without session_id")
	}
}

// macOS mdnsd иногда возвращает TXT с внутренними \" (escape'd JSON без
// внешних кавычек). Прежняя реализация на этом ломалась.
func TestNewSessionSummaryFromEntry_InnerEscapes(t *testing.T) {
	raw := `{\"session_id\":\"abc\",\"name\":\"n\",\"count\":1}`
	got, err := NewSessionSummaryFromEntry(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got.SessionID != "abc" || got.Name != "n" || got.Count != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestNewSessionSummaryFromEntry_Garbage(t *testing.T) {
	if _, err := NewSessionSummaryFromEntry(`not json at all`); err == nil {
		t.Error("expected error on garbage")
	}
}
