// Package app provides high-level application workflows such as loading
// configuration and building the search index.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mbrt/qq/internal/config"
	"github.com/mbrt/qq/internal/document"
	"github.com/mbrt/qq/internal/index"
	"github.com/mbrt/qq/internal/scanner"
)

// LoadAndIndex loads the config, scans directories, and reconciles the index.
// The caller is responsible for closing the returned index.
func LoadAndIndex(ctx context.Context, cfgFile string) (*index.Index, config.Config, error) {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return nil, config.Config{}, fmt.Errorf("loading config: %w", err)
	}
	docs, err := scanner.Scan(cfg.Directories)
	if err != nil {
		return nil, cfg, fmt.Errorf("scanning directories: %w", err)
	}
	slog.Info("Scanned files", "documents", len(docs))

	idx, err := index.Open(cfg.IndexPath)
	if err != nil {
		return nil, cfg, fmt.Errorf("opening index: %w", err)
	}
	slog.Info("Re-indexing documents")
	if err := reconcile(ctx, idx, docs); err != nil {
		idx.Close()
		return nil, cfg, err
	}
	return idx, cfg, nil
}

// Watch rescans the directories at every interval and applies the changes to
// the index, until ctx is cancelled. If a rescan fails, the index keeps its
// contents and the next rescan tries again.
func Watch(ctx context.Context, idx *index.Index, dirs []config.Directory, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var last scanner.Snapshot
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		snap, err := rescan(ctx, idx, dirs, last)
		if err != nil {
			slog.Error("Rescan failed", "err", err)
			continue
		}
		last = snap
	}
}

func rescan(ctx context.Context, idx *index.Index, dirs []config.Directory, last scanner.Snapshot) (scanner.Snapshot, error) {
	docs, snap, err := scanner.ScanChanged(dirs, last)
	if errors.Is(err, scanner.ErrUnchanged) {
		return last, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scanning directories: %w", err)
	}
	return snap, reconcile(ctx, idx, docs)
}

func reconcile(ctx context.Context, idx *index.Index, docs []document.Document) error {
	stats, err := idx.Reconcile(ctx, docs)
	if err != nil {
		return fmt.Errorf("reconciling index: %w", err)
	}
	reindexed := stats.Added + stats.Updated + stats.Removed
	if reindexed > 0 {
		slog.Info("Re-indexed documents",
			"added", stats.Added,
			"updated", stats.Updated,
			"removed", stats.Removed)
	}
	slog.Info("Index up to date", "documents", stats.Unchanged+stats.Added+stats.Updated)
	return nil
}
