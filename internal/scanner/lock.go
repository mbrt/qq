package scanner

import (
	"log/slog"
	"os"
	"path/filepath"

	"github.com/mbrt/qq/internal/config"
)

// lockRepos takes a shared flock on the .git directory of each repository that
// contains one of the directories, and returns a function that releases them.
// A program that updates the files under an exclusive flock on .git, such as
// k8s/sync.sh, then never overlaps with a scan.
//
// If a lock fails, the scan can still run: at worst it misses part of an
// update, and the next scan corrects that.
func lockRepos(dirs []config.Directory) (unlock func()) {
	var locks []*os.File
	for _, dir := range dirs {
		gitDir := findGitDir(dir.Path)
		if gitDir == "" {
			continue
		}
		f, err := lockShared(gitDir)
		if err != nil {
			slog.Warn("Scanning without a lock", "path", gitDir, "err", err)
			continue
		}
		locks = append(locks, f)
	}
	return func() {
		for _, f := range locks {
			f.Close()
		}
	}
}

// findGitDir returns the .git directory in dir or in its closest parent, or an
// empty string if there is none.
func findGitDir(dir string) string {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		gitDir := filepath.Join(dir, ".git")
		if info, err := os.Stat(gitDir); err == nil && info.IsDir() {
			return gitDir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
