package handler

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"ldrop/dto"
	"ldrop/service"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pierrec/lz4/v4"
)

func setup(t *testing.T) (*FileHandler, *dto.ShareSession, string) {
	t.Helper()
	fs := service.NewFileService(t.TempDir())

	srcDir := t.TempDir()
	filePath := filepath.Join(srcDir, "data.bin")
	payload := bytes.Repeat([]byte("A"), 1024)
	if err := os.WriteFile(filePath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	dirPath := filepath.Join(srcDir, "mydir")
	os.MkdirAll(dirPath, 0o755)
	os.WriteFile(filepath.Join(dirPath, "x.txt"), []byte("in-dir"), 0o644)

	sess := &dto.ShareSession{
		SessionID: "sess-1",
		Name:      "test",
		Items: []*dto.ShareItem{
			{ItemID: "file-1", Name: "data.bin", Type: dto.ItemFile, Size: int64(len(payload)), Path: filePath},
			{ItemID: "dir-1", Name: "mydir", Type: dto.ItemDir, Size: -1, Path: dirPath},
		},
	}
	fs.Share(sess)

	return NewFileHandler(fs), sess, filePath
}

func TestManifest(t *testing.T) {
	h, sess, _ := setup(t)

	req := httptest.NewRequest(http.MethodGet, "/manifest?session_id=sess-1", nil)
	w := httptest.NewRecorder()
	h.HandleManifest(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("code = %d", w.Code)
	}
	got := &dto.ShareSession{}
	if err := json.NewDecoder(w.Body).Decode(got); err != nil {
		t.Fatal(err)
	}
	if got.SessionID != sess.SessionID || len(got.Items) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestManifest_Unknown(t *testing.T) {
	h, _, _ := setup(t)
	req := httptest.NewRequest(http.MethodGet, "/manifest?session_id=nope", nil)
	w := httptest.NewRecorder()
	h.HandleManifest(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("code = %d, want 404", w.Code)
	}
}

func TestDownload_Full(t *testing.T) {
	h, _, _ := setup(t)

	req := httptest.NewRequest(http.MethodGet, "/download?session_id=sess-1&item_id=file-1", nil)
	w := httptest.NewRecorder()
	h.HandleDownload(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("code = %d", w.Code)
	}
	if w.Body.Len() != 1024 {
		t.Errorf("body len = %d, want 1024", w.Body.Len())
	}
}

func TestDownload_Range(t *testing.T) {
	h, _, _ := setup(t)

	req := httptest.NewRequest(http.MethodGet, "/download?session_id=sess-1&item_id=file-1", nil)
	req.Header.Set("Range", "bytes=100-199")
	w := httptest.NewRecorder()
	h.HandleDownload(w, req)

	if w.Code != http.StatusPartialContent {
		t.Fatalf("code = %d, want 206", w.Code)
	}
	if w.Body.Len() != 100 {
		t.Errorf("body len = %d, want 100", w.Body.Len())
	}
	if cr := w.Header().Get("Content-Range"); cr != "bytes 100-199/1024" {
		t.Errorf("Content-Range = %q", cr)
	}
}

func TestDownload_MethodCheck(t *testing.T) {
	h, _, _ := setup(t)
	req := httptest.NewRequest(http.MethodPost, "/download?session_id=sess-1&item_id=file-1", nil)
	w := httptest.NewRecorder()
	h.HandleDownload(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("code = %d", w.Code)
	}
}

func TestDownload_NotAFile(t *testing.T) {
	h, _, _ := setup(t)
	req := httptest.NewRequest(http.MethodGet, "/download?session_id=sess-1&item_id=dir-1", nil)
	w := httptest.NewRecorder()
	h.HandleDownload(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("code = %d, want 400", w.Code)
	}
}

func TestArchive_Streams(t *testing.T) {
	h, _, _ := setup(t)

	req := httptest.NewRequest(http.MethodGet, "/archive?session_id=sess-1&item_id=dir-1", nil)
	w := httptest.NewRecorder()
	h.HandleArchive(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("code = %d", w.Code)
	}

	lz4r := lz4.NewReader(w.Body)
	tr := tar.NewReader(lz4r)
	names := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(tr)
		names[hdr.Name] = string(content)
	}
	if names["x.txt"] != "in-dir" {
		t.Errorf("archive content: %+v", names)
	}
}

func TestArchive_NotADir(t *testing.T) {
	h, _, _ := setup(t)
	req := httptest.NewRequest(http.MethodGet, "/archive?session_id=sess-1&item_id=file-1", nil)
	w := httptest.NewRecorder()
	h.HandleArchive(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("code = %d, want 400", w.Code)
	}
}
