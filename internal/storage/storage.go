package storage

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type ArtifactStore struct {
	rootDir string
}

func NewArtifactStore(dataDir string) (*ArtifactStore, error) {
	root := filepath.Join(dataDir, "artifacts")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create artifacts root: %w", err)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &ArtifactStore{rootDir: abs}, nil
}

func (s *ArtifactStore) resolvePrefix(prefix string) (string, error) {
	cleanPrefix := filepath.Clean(strings.TrimPrefix(prefix, "/"))
	if cleanPrefix == "." || cleanPrefix == "" || strings.HasPrefix(cleanPrefix, "..") {
		return "", errors.New("invalid artifact prefix")
	}
	target := filepath.Join(s.rootDir, cleanPrefix)
	if !strings.HasPrefix(target, s.rootDir+string(filepath.Separator)) {
		return "", errors.New("path escapes artifact root")
	}
	return target, nil
}

func (s *ArtifactStore) WriteDir(prefix, srcDir string) error {
	destDir, err := s.resolvePrefix(prefix)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(destDir); err != nil {
		return err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(destDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		srcFile, err := os.Open(path)
		if err != nil {
			return err
		}
		defer srcFile.Close()
		dstFile, err := os.Create(target)
		if err != nil {
			return err
		}
		defer dstFile.Close()
		_, err = io.Copy(dstFile, srcFile)
		return err
	})
}

func (s *ArtifactStore) OpenFile(prefix, relPath string) (*os.File, os.FileInfo, error) {
	baseDir, err := s.resolvePrefix(prefix)
	if err != nil {
		return nil, nil, err
	}
	cleanRel := filepath.Clean("/" + relPath)
	full := filepath.Join(baseDir, strings.TrimPrefix(cleanRel, "/"))
	if full != baseDir && !strings.HasPrefix(full, baseDir+string(filepath.Separator)) {
		return nil, nil, errors.New("path traversal blocked")
	}
	info, err := os.Stat(full)
	if err == nil && info.IsDir() {
		full = filepath.Join(full, "index.html")
		info, err = os.Stat(full)
	}
	if err != nil {
		// Try clean directory index fallback e.g. /quickstart -> /quickstart/index.html
		if !strings.HasSuffix(full, ".html") && !strings.Contains(filepath.Base(full), ".") {
			alt := filepath.Join(full, "index.html")
			if altInfo, altErr := os.Stat(alt); altErr == nil && !altInfo.IsDir() {
				full = alt
				info = altInfo
				err = nil
			}
		}
	}
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, nil, err
	}
	return f, info, nil
}

func (s *ArtifactStore) ExportZip(prefix string, w io.Writer) error {
	baseDir, err := s.resolvePrefix(prefix)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	defer zw.Close()

	return filepath.WalkDir(baseDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(baseDir, path)
		if err != nil {
			return err
		}
		// Exclude internal search_chunks.json from public offline zip
		if rel == "search_chunks.json" {
			return nil
		}
		fw, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(fw, f)
		return err
	})
}
