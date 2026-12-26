package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mbrt/qq/internal/serve"
)

// A running server picks up the changes that git pulls, without a restart.
func TestWatch_FollowsGitPulls(t *testing.T) {
	base := t.TempDir()
	upstream := filepath.Join(base, "upstream")
	clone := filepath.Join(base, "clone")
	const dated = "---\ntitle: %s\nsaved: 2026-01-01T00:00:00Z\n---\n%s\n"
	commit := func(msg string) {
		git(t, upstream, "add", ".")
		git(t, upstream, "commit", "-qm", msg)
	}

	require.NoError(t, os.MkdirAll(filepath.Join(upstream, "notes"), 0o755))
	git(t, upstream, "init", "-q")
	write(t, upstream, "notes/edited.md", fmt.Sprintf(dated, "Edited", "aardvark"))
	write(t, upstream, "notes/removed.md", fmt.Sprintf(dated, "Removed", "buffalo"))
	commit("first")
	git(t, base, "clone", "-q", "upstream", "clone")

	cfgFile := filepath.Join(base, "config.yaml")
	write(t, base, "config.yaml", fmt.Sprintf("directories:\n  - path: %s/notes\nindex_path: %s/index\n", clone, base))

	ctx, cancel := context.WithCancel(context.Background())
	idx, cfg, err := LoadAndIndex(ctx, cfgFile)
	require.NoError(t, err)
	srv, err := serve.NewServer(idx, cfg.Directories)
	require.NoError(t, err)

	port := make(chan int, 1)
	served, watched := make(chan error, 1), make(chan struct{})
	go func() { served <- srv.Serve(ctx, 0, func(p int) { port <- p }) }()
	go func() {
		Watch(ctx, idx, cfg.Directories, 20*time.Millisecond)
		close(watched)
	}()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-served)
		<-watched
		idx.Close()
	})
	addr := fmt.Sprintf("http://localhost:%d", <-port)
	finds := func(query, id string) bool {
		resp, err := http.Get(addr + "/search?q=" + url.QueryEscape(query))
		if !assert.NoError(t, err) {
			return false
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return assert.NoError(t, err) && resp.StatusCode == http.StatusOK &&
			strings.Contains(string(body), "/read/"+id)
	}
	require.True(t, finds("aardvark", "edited.md"))
	require.True(t, finds("buffalo", "removed.md"))

	write(t, upstream, "notes/edited.md", fmt.Sprintf(dated, "Edited", "chameleon"))
	write(t, upstream, "notes/added.md", "dromedary")
	require.NoError(t, os.Remove(filepath.Join(upstream, "notes", "removed.md")))
	commit("second")
	git(t, clone, "fetch", "-q", "origin", "HEAD")
	git(t, clone, "reset", "-q", "--hard", "FETCH_HEAD")

	require.Eventually(t, func() bool { return finds("dromedary", "added.md") }, 10*time.Second, 20*time.Millisecond)
	assert.Eventually(t, func() bool { return finds("chameleon", "edited.md") }, 10*time.Second, 20*time.Millisecond)
	assert.Eventually(t, func() bool { return !finds("buffalo", "removed.md") }, 10*time.Second, 20*time.Millisecond)
	assert.False(t, finds("aardvark", "edited.md"))
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

func write(t *testing.T, base, rel, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(base, rel), []byte(content), 0o644))
}
