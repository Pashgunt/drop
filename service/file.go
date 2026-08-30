package service

import (
	"archive/tar"
	"fmt"
	"io"
	"ldrop/dto"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pierrec/lz4/v4"
)

type FileService struct {
	mu          sync.RWMutex
	sessions    map[string]*dto.ShareSession
	downloadDir string
}

func NewFileService(downloadDir string) *FileService {
	return &FileService{
		sessions:    make(map[string]*dto.ShareSession),
		downloadDir: downloadDir,
	}
}

func (fs *FileService) Share(session *dto.ShareSession) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	fs.sessions[session.SessionID] = session
}

func (fs *FileService) GetSession(sessionID string) (*dto.ShareSession, bool) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	s, ok := fs.sessions[sessionID]
	return s, ok
}

func (fs *FileService) GetItem(sessionID, itemID string) (*dto.ShareItem, bool) {
	s, ok := fs.GetSession(sessionID)
	if !ok {
		return nil, false
	}
	for _, it := range s.Items {
		if it.ItemID == itemID {
			return it, true
		}
	}
	return nil, false
}

func (fs *FileService) Remove(sessionID string) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	delete(fs.sessions, sessionID)
}

func (fs *FileService) DownloadDir() string {
	return fs.downloadDir
}

// OpenSaveFile creates (or truncates) the destination file inside the
// configured download dir and returns it. Caller is responsible for closing.
// name is treated as a relative path — parent dirs are created as needed.
func (fs *FileService) OpenSaveFile(name string) (*os.File, error) {
	if err := os.MkdirAll(fs.downloadDir, 0o755); err != nil {
		return nil, fmt.Errorf("create download dir: %w", err)
	}

	savePath := filepath.Join(fs.downloadDir, filepath.Clean(name))
	if err := os.MkdirAll(filepath.Dir(savePath), 0o755); err != nil {
		return nil, fmt.Errorf("create parent dir: %w", err)
	}

	f, err := os.OpenFile(savePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open file: %w", err)
	}

	return f, nil
}

// Save streams the reader into a file in the download dir.
func (fs *FileService) Save(name string, r io.Reader) error {
	out, err := fs.OpenSaveFile(name)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, r); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	return nil
}

// WriteDirArchive walks dir and writes a tar stream compressed with LZ4 to w.
// The archive is streamed — memory stays flat regardless of directory size.
func (fs *FileService) WriteDirArchive(dir string, w io.Writer) error {
	lz4w := lz4.NewWriter(w)
	tw := tar.NewWriter(lz4w)

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}

		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)

		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}

		if !info.Mode().IsRegular() {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()

		if _, err := io.Copy(tw, f); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		_ = tw.Close()
		_ = lz4w.Close()
		return err
	}
	if err := tw.Close(); err != nil {
		_ = lz4w.Close()
		return err
	}
	return lz4w.Close()
}

// ExtractDirArchive reads an LZ4-compressed tar stream and extracts it into
// downloadDir/name. Refuses paths that escape the destination directory.
func (fs *FileService) ExtractDirArchive(name string, r io.Reader) error {
	if err := os.MkdirAll(fs.downloadDir, 0o755); err != nil {
		return fmt.Errorf("create download dir: %w", err)
	}

	destDir := filepath.Join(fs.downloadDir, filepath.Clean(name))
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("create dest dir: %w", err)
	}
	destPrefix := filepath.Clean(destDir) + string(os.PathSeparator)

	lz4r := lz4.NewReader(r)
	tr := tar.NewReader(lz4r)

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar next: %w", err)
		}

		cleanName := filepath.Clean(hdr.Name)
		if cleanName == "." || cleanName == "" {
			continue
		}
		if filepath.IsAbs(cleanName) || strings.HasPrefix(cleanName, "..") {
			return fmt.Errorf("unsafe archive entry: %s", hdr.Name)
		}

		target := filepath.Join(destDir, cleanName)
		if target != filepath.Clean(destDir) && !strings.HasPrefix(target, destPrefix) {
			return fmt.Errorf("unsafe archive entry: %s", hdr.Name)
		}

		mode := os.FileMode(hdr.Mode) & os.ModePerm
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, mode|0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode|0o600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		default:
			// symlinks, devices, etc. — пропускаем ради безопасности
		}
	}
}
