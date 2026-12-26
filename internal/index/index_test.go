package index

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/blevesearch/bleve/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mbrt/qq/internal/document"
)

func TestOpenAndClose(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "idx")
	idx, err := Open(dir)
	require.NoError(t, err)
	require.NoError(t, idx.Close())
}

func TestReconcile_AddNew(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{ID: "a.md", Title: "Alpha", Contents: "alpha content", Updated: time.Now()},
		{ID: "b.md", Title: "Beta", Contents: "beta content", Updated: time.Now()},
	}
	stats, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Added)
	assert.Equal(t, 0, stats.Updated)
	assert.Equal(t, 0, stats.Removed)
}

func TestReconcile_RemoveStale(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{ID: "a.md", Title: "Alpha", Contents: "alpha", Updated: time.Now()},
		{ID: "b.md", Title: "Beta", Contents: "beta", Updated: time.Now()},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	// Remove b.md.
	stats, err := idx.Reconcile(context.Background(), docs[:1])
	require.NoError(t, err)
	assert.Equal(t, 0, stats.Added)
	assert.Equal(t, 1, stats.Removed)
	assert.Equal(t, 1, stats.Unchanged)
}

func TestReconcile_MultipleBatches(t *testing.T) {
	idx := openTestIndex(t)
	docs := make([]document.Document, 2*reconcileBatchSize+1)
	for i := range docs {
		docs[i] = document.Document{ID: fmt.Sprintf("%d.md", i), Contents: "alpha"}
	}
	stats, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)
	assert.Equal(t, len(docs), stats.Added)

	res, err := idx.Search("alpha")
	require.NoError(t, err)
	assert.Equal(t, len(docs), res.Total)

	stats, err = idx.Reconcile(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, len(docs), stats.Removed)
	res, err = idx.Search("alpha")
	require.NoError(t, err)
	assert.Zero(t, res.Total)
}

func TestReconcile_UpdateChanged(t *testing.T) {
	idx := openTestIndex(t)
	now := time.Now()
	docs := []document.Document{
		{ID: "a.md", Title: "Alpha", Contents: "alpha", Updated: now, ModTime: now},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	// The date in the frontmatter stays the same when the text changes.
	docs[0].ModTime = now.Add(time.Hour)
	docs[0].Contents = "alpha updated"
	stats, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)
	assert.Equal(t, 0, stats.Added)
	assert.Equal(t, 1, stats.Updated)
}

func TestReconcile_Unchanged(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{ID: "a.md", Title: "Alpha", Contents: "alpha", Updated: time.Now()},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	stats, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)
	assert.Equal(t, 0, stats.Added)
	assert.Equal(t, 0, stats.Updated)
	assert.Equal(t, 0, stats.Removed)
	assert.Equal(t, 1, stats.Unchanged)
}

func TestSearch(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{ID: "a.md", Title: "Concurrency in Go", Contents: "goroutines and channels", Tags: []string{"go"}, Updated: time.Now()},
		{ID: "b.md", Title: "Python Basics", Contents: "lists and dictionaries", Tags: []string{"python"}, Updated: time.Now()},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	res, err := idx.Search("goroutines")
	require.NoError(t, err)
	assert.Equal(t, 1, res.Total)
	assert.Equal(t, "Concurrency in Go", res.Hits[0].Title)
}

func TestSearch_TitleBoost(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{ID: "a.md", Title: "Kubernetes Guide", Contents: "containers and orchestration", Updated: time.Now()},
		{ID: "b.md", Title: "Container Basics", Contents: "kubernetes deployment patterns", Updated: time.Now()},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	res, err := idx.Search("kubernetes")
	require.NoError(t, err)
	require.Equal(t, 2, res.Total)
	assert.Equal(t, "Kubernetes Guide", res.Hits[0].Title, "title match should rank higher")
}

func TestSearch_TagBoost(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{ID: "a.md", Title: "Article One", Contents: "general content", Tags: []string{"kubernetes"}, Updated: time.Now()},
		{ID: "b.md", Title: "Article Two", Contents: "kubernetes deployment patterns", Updated: time.Now()},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	res, err := idx.Search("kubernetes")
	require.NoError(t, err)
	require.Equal(t, 2, res.Total)
	assert.Equal(t, "Article One", res.Hits[0].Title, "tag match should rank higher than body match")
}

func TestSearch_TagAlias(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{ID: "a.md", Title: "Go Article", Contents: "goroutines", Tags: []string{"work"}, Updated: time.Now()},
		{ID: "b.md", Title: "Python Article", Contents: "lists", Tags: []string{"personal"}, Updated: time.Now()},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	tests := []struct {
		query string
		want  string
	}{
		{"tags:work", "Go Article"},
		{"tag:work", "Go Article"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			res, err := idx.Search(tt.query)
			require.NoError(t, err)
			require.Equal(t, 1, res.Total)
			assert.Equal(t, tt.want, res.Hits[0].Title)
		})
	}
}

func TestNormalizeQuery(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"tag:work", "tags:work"},
		{"tags:work", "tags:work"},
		{"Tag:work", "tags:work"},
		{"TAG:work", "tags:work"},
		{"tag:work goroutines", "tags:work goroutines"},
		{"goroutines", "goroutines"},
		{"url:x.com", "url_host:x.com"},
		{"URL:example.com", "url_host:example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			assert.Equal(t, tt.want, normalizeQuery(tt.input))
		})
	}
}

func TestUnfieldedTerms(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"goroutines", "goroutines"},
		{"goroutines channels", "goroutines channels"},
		{`updated:>"2026-03-25"`, ""},
		{`tags:work goroutines`, "goroutines"},
		{`+updated:>="2026-03-01" +updated:<="2026-03-31"`, ""},
		{`goroutines updated:>"2026-03-25"`, "goroutines"},
		{`source:instapaper kubernetes`, "kubernetes"},
		{`+tags:work +source:instapaper`, ""},
		{`"light beer"`, "light beer"},
		{`title:"my doc" search`, "search"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			qsq := bleve.NewQueryStringQuery(tt.input)
			assert.Equal(t, tt.want, unfieldedTerms(qsq))
		})
	}
}

func TestSearch_URLHost(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{ID: "a.md", Title: "Tweet", Contents: "interesting thread", URL: "https://x.com/i/status/1234", Updated: time.Now()},
		{ID: "b.md", Title: "Blog Post", Contents: "interesting article", URL: "https://example.com/post/42", Updated: time.Now()},
		{ID: "c.md", Title: "No URL", Contents: "interesting stuff", Updated: time.Now()},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	tests := []struct {
		query string
		want  string
	}{
		{"url:x.com", "Tweet"},
		{"url:example.com", "Blog Post"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			res, err := idx.Search(tt.query)
			require.NoError(t, err)
			require.Equal(t, 1, res.Total)
			assert.Equal(t, tt.want, res.Hits[0].Title)
		})
	}
}

func TestSearch_DateRangeNoFalsePositives(t *testing.T) {
	idx := openTestIndex(t)
	now := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	docs := []document.Document{
		{
			ID:       "a.md",
			Title:    "Linux disk encryption (2021-03) pc",
			Contents: "ext4 vs btrfs",
			Tags:     []string{"pc"},
			Updated:  time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC),
		},
		{
			ID:       "b.md",
			Title:    "Recent article",
			Contents: "something new",
			Tags:     []string{"news"},
			Updated:  now,
		},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	res, err := idx.Search(`updated:>"2026-03-25"`)
	require.NoError(t, err)
	require.Equal(t, 1, res.Total)
	assert.Equal(t, "Recent article", res.Hits[0].Title)
}

func TestRead(t *testing.T) {
	idx := openTestIndex(t)
	docs := []document.Document{
		{
			ID:       "a.md",
			Title:    "Test Article",
			Author:   "Author",
			URL:      "https://example.com",
			Source:   "instapaper",
			Tags:     []string{"test"},
			Contents: "Some content here",
			Updated:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	_, err := idx.Reconcile(context.Background(), docs)
	require.NoError(t, err)

	result, err := idx.Read("a.md")
	require.NoError(t, err)
	assert.Equal(t, "Test Article", result.Title)
	assert.Equal(t, "Author", result.Author)
	assert.Equal(t, "https://example.com", result.URL)
	assert.Equal(t, "instapaper", result.Source)
	assert.Equal(t, []string{"test"}, result.Tags)
	assert.Contains(t, result.Contents, "Some content")
}

func TestRead_NotFound(t *testing.T) {
	idx := openTestIndex(t)
	_, err := idx.Read("nonexistent.md")
	assert.Error(t, err)
}

func TestExtractHost(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"https://x.com/i/status/1234", "x.com"},
		{"https://example.com/post/42", "example.com"},
		{"http://localhost:8080/path", "localhost"},
		{"", ""},
		{"not-a-url", ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			assert.Equal(t, tt.want, extractHost(tt.input))
		})
	}
}

func TestStripHTMLTags(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello <mark>world</mark>", "hello world"},
		{"no tags", "no tags"},
		{"<b>bold</b> and <i>italic</i>", "bold and italic"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			assert.Equal(t, tt.want, StripHTMLTags(tt.input))
		})
	}
}

func openTestIndex(t *testing.T) *Index {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "idx")
	idx, err := Open(dir)
	require.NoError(t, err)
	t.Cleanup(func() { idx.Close() })
	return idx
}
