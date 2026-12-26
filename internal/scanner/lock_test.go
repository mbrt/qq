//go:build linux || darwin

package scanner

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mbrt/qq/internal/config"
)

func TestScanChanged_WaitsForPull(t *testing.T) {
	repo := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0o755))
	writeFile(t, repo, "notes/a.md", "half")

	pull := openGitDir(t, repo)
	require.NoError(t, syscall.Flock(int(pull.Fd()), syscall.LOCK_EX))

	contents := make(chan string, 1)
	go func() {
		docs, err := Scan([]config.Directory{{Path: filepath.Join(repo, "notes")}})
		if err != nil || len(docs) != 1 {
			contents <- "scan failed"
			return
		}
		contents <- docs[0].Contents
	}()

	select {
	case <-contents:
		t.Fatal("the scan did not wait for the pull")
	case <-time.After(100 * time.Millisecond):
	}
	writeFile(t, repo, "notes/a.md", "complete")
	require.NoError(t, pull.Close())
	assert.Equal(t, "complete", <-contents)
}

func TestLockRepos_BlocksPull(t *testing.T) {
	repo := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0o755))
	pull := openGitDir(t, repo)

	unlock := lockRepos([]config.Directory{{Path: filepath.Join(repo, "notes")}, {Path: repo}})
	assert.ErrorIs(t, syscall.Flock(int(pull.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK)
	unlock()
	assert.NoError(t, syscall.Flock(int(pull.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
}

func openGitDir(t *testing.T, repo string) *os.File {
	t.Helper()
	f, err := os.Open(filepath.Join(repo, ".git"))
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	return f
}
