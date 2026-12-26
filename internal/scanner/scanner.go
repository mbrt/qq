// Package scanner walks configured directories and parses markdown documents.
package scanner

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/mbrt/qq/internal/config"
	"github.com/mbrt/qq/internal/document"
)

// ErrUnchanged reports that no file changed since the previous scan.
var ErrUnchanged = errors.New("no file changed")

// Snapshot identifies the state of the scanned files, by path.
type Snapshot map[string]fileState

type fileState struct {
	modTime int64
	size    int64
}

// Scan walks all configured directories and returns parsed documents.
func Scan(dirs []config.Directory) ([]document.Document, error) {
	docs, _, err := ScanChanged(dirs, nil)
	return docs, err
}

// ScanChanged is like Scan, but returns ErrUnchanged without reading any file
// if the files still match the last snapshot. A nil snapshot matches nothing.
// It also returns the snapshot of the files it scanned.
//
// While it runs, it holds a shared lock on the git repositories that contain
// the directories. See lockRepos.
func ScanChanged(dirs []config.Directory, last Snapshot) ([]document.Document, Snapshot, error) {
	unlock := lockRepos(dirs)
	defer unlock()

	snap, err := takeSnapshot(dirs)
	if err != nil {
		return nil, nil, err
	}
	if last != nil && maps.Equal(snap, last) {
		return nil, last, ErrUnchanged
	}
	var docs []document.Document
	for _, dir := range dirs {
		d, err := scanDir(dir.Path)
		if err != nil {
			return nil, nil, fmt.Errorf("scanning %q: %w", dir.Path, err)
		}
		docs = append(docs, d...)
	}
	return docs, snap, nil
}

func takeSnapshot(dirs []config.Directory) (Snapshot, error) {
	snap := Snapshot{}
	for _, dir := range dirs {
		err := walk(dir.Path, func(path, _ string, info fs.FileInfo) error {
			snap[path] = fileState{info.ModTime().UnixNano(), info.Size()}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("listing %q: %w", dir.Path, err)
		}
	}
	return snap, nil
}

func scanDir(root string) ([]document.Document, error) {
	var docs []document.Document
	err := walk(root, func(path, rel string, info fs.FileInfo) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading %q: %w", path, err)
		}
		filename := strings.TrimSuffix(info.Name(), ".md")
		doc := document.Parse(rel, filename, data, info.ModTime())
		doc.Path = path
		docs = append(docs, doc)
		return nil
	})
	return docs, err
}

// walk calls fn for each markdown file under root, with its absolute path and
// its path relative to root.
func walk(root string, fn func(path, rel string, info fs.FileInfo) error) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return fn(path, rel, info)
	})
}
