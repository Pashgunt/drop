package service

import (
	"archive/tar"
	"bytes"
	"context"
	"ldrop/dto"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pierrec/lz4/v4"
)

func TestArchiveRoundtrip(t *testing.T) {
	src := t.TempDir()
	must(t, os.WriteFile(filepath.Join(src, "a.txt"), []byte("hello a"), 0o644))
	must(t, os.MkdirAll(filepath.Join(src, "sub"), 0o755))
	must(t, os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("hello b"), 0o644))

	fs := NewFileService(t.TempDir())
	var buf bytes.Buffer
	if err := fs.WriteDirArchive(context.Background(), src, &buf); err != nil {
		t.Fatalf("WriteDirArchive: %v", err)
	}

	if err := fs.ExtractDirArchive("restored", &buf); err != nil {
		t.Fatalf("ExtractDirArchive: %v", err)
	}

	dst := filepath.Join(fs.DownloadDir(), "restored")
	checkFile(t, filepath.Join(dst, "a.txt"), "hello a")
	checkFile(t, filepath.Join(dst, "sub", "b.txt"), "hello b")
}

func TestExtractDirArchive_RejectsZipSlip(t *testing.T) {
	var buf bytes.Buffer
	lz4w := lz4.NewWriter(&buf)
	tw := tar.NewWriter(lz4w)

	payload := []byte("evil")
	hdr := &tar.Header{
		Name:     "../pwned",
		Mode:     0o644,
		Size:     int64(len(payload)),
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	must(t, tw.Close())
	must(t, lz4w.Close())

	fs := NewFileService(t.TempDir())
	err := fs.ExtractDirArchive("target", &buf)
	if err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected unsafe error, got %v", err)
	}

	if _, err := os.Stat(filepath.Join(fs.DownloadDir(), "pwned")); !os.IsNotExist(err) {
		t.Errorf("pwned file exists — zip-slip protection failed")
	}
}

func TestOpenSaveFile_CreatesParentDirs(t *testing.T) {
	fs := NewFileService(t.TempDir())
	f, err := fs.OpenSaveFile(filepath.Join("nested", "deep", "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("hi"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	checkFile(t, filepath.Join(fs.DownloadDir(), "nested", "deep", "file.txt"), "hi")
}

func TestFileService_ShareGetRemove(t *testing.T) {
	fs := NewFileService(t.TempDir())
	s := &dto.ShareSession{
		SessionID: "sid",
		Items: []*dto.ShareItem{
			{ItemID: "a", Name: "a.txt", Type: dto.ItemFile, Size: 5, Path: "/tmp/a.txt"},
			{ItemID: "b", Name: "b", Type: dto.ItemDir, Size: -1, Path: "/tmp/b"},
		},
	}
	fs.Share(s)

	got, ok := fs.GetSession("sid")
	if !ok || got != s {
		t.Fatal("GetSession failed")
	}
	item, ok := fs.GetItem("sid", "b")
	if !ok || item.Type != dto.ItemDir {
		t.Fatal("GetItem(b) failed")
	}
	if _, ok := fs.GetItem("sid", "missing"); ok {
		t.Error("GetItem should fail for unknown item id")
	}
	fs.Remove("sid")
	if _, ok := fs.GetSession("sid"); ok {
		t.Error("session still present after Remove")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(b) != want {
		t.Errorf("%s: got %q, want %q", path, string(b), want)
	}
}
