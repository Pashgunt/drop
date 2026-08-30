package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"ldrop/dto"
	"os"
	"path/filepath"
	"testing"
)

func TestResumeOffset_MetaMatchesPart(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "f.part")
	meta := filepath.Join(dir, "f.part.meta")

	if err := os.WriteFile(part, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := partMeta{Sha256: "abc123", Size: 20}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(meta, b, 0o644); err != nil {
		t.Fatal(err)
	}

	item := &dto.ShareItem{Sha256: "abc123", Size: 20}
	if got := resumeOffset(part, meta, item); got != 5 {
		t.Errorf("offset = %d, want 5", got)
	}
}

func TestResumeOffset_MetaMismatch(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "f.part")
	meta := filepath.Join(dir, "f.part.meta")

	os.WriteFile(part, []byte("hello"), 0o644)
	b, _ := json.Marshal(partMeta{Sha256: "OLD", Size: 20})
	os.WriteFile(meta, b, 0o644)

	item := &dto.ShareItem{Sha256: "NEW", Size: 20}
	if got := resumeOffset(part, meta, item); got != 0 {
		t.Errorf("expected 0 on sha256 mismatch, got %d", got)
	}
}

func TestResumeOffset_NoMeta(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "f.part")
	os.WriteFile(part, []byte("hello"), 0o644)

	item := &dto.ShareItem{Sha256: "abc", Size: 20}
	if got := resumeOffset(part, filepath.Join(dir, "missing.meta"), item); got != 0 {
		t.Errorf("expected 0 without meta, got %d", got)
	}
}

func TestResumeOffset_PartComplete(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "f.part")
	meta := filepath.Join(dir, "f.part.meta")

	os.WriteFile(part, []byte("full-file"), 0o644)
	b, _ := json.Marshal(partMeta{Sha256: "abc", Size: 9})
	os.WriteFile(meta, b, 0o644)

	item := &dto.ShareItem{Sha256: "abc", Size: 9}
	// .part уже равен целевому размеру — начинаем сначала (либо и вовсе не резюмировать).
	if got := resumeOffset(part, meta, item); got != 0 {
		t.Errorf("expected 0 when part == item.Size, got %d", got)
	}
}

func TestSeedHasher_MatchesFreshHash(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "f.part")
	data := []byte("resume seed test")
	os.WriteFile(part, data, 0o644)

	h := sha256.New()
	if err := seedHasher(h, part, int64(len(data))); err != nil {
		t.Fatal(err)
	}
	got := hex.EncodeToString(h.Sum(nil))

	direct := sha256.Sum256(data)
	want := hex.EncodeToString(direct[:])
	if got != want {
		t.Errorf("seed hash %s != direct %s", got, want)
	}
}
