package session

import (
	"fmt"
	"testing"
	"time"

	"ftpgo/internal/model"
)

func TestDirCache_50kEntries_FilterSortPaginate(t *testing.T) {
	c := newDirCache()
	const n = 50000
	entries := make([]model.Entry, 0, n+2)
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	entries = append(entries, model.Entry{Name: ".env", Path: "/big/.env", Size: 12, ModTime: baseTime})
	entries = append(entries, model.Entry{Name: "sub_dir", Path: "/big/sub_dir", IsDir: true, ModTime: baseTime})
	for i := 0; i < n; i++ {
		entries = append(entries, model.Entry{
			Name:    fmt.Sprintf("file_%05d.log", i),
			Path:    fmt.Sprintf("/big/file_%05d.log", i),
			Size:    int64(i * 10),
			ModTime: baseTime.Add(time.Duration(i) * time.Second),
		})
	}

	c.Put("/big", entries)

	// 1) Hidden file excluded when showHidden=false, pagination returns page 1 cleanly
	page, ok := c.Query(model.RemoteDirQuery{
		Path:       "/big",
		ShowHidden: false,
		SortField:  "size",
		SortDir:    "desc",
		Offset:     0,
		Limit:      200,
	})
	if !ok || !page.FromCache {
		t.Fatalf("expected cache hit")
	}
	if page.TotalCount != n+2 || page.MatchCount != n+1 {
		t.Fatalf("unexpected counts: total=%d match=%d", page.TotalCount, page.MatchCount)
	}
	if len(page.Items) != 200 {
		t.Fatalf("expected 200 items, got %d", len(page.Items))
	}
	if !page.Items[0].IsDir || page.Items[0].Name != "sub_dir" {
		t.Fatalf("expected directory first regardless of sort desc, got %+v", page.Items[0])
	}
	if page.Items[1].Name != "file_49999.log" {
		t.Fatalf("expected largest file second, got %+v", page.Items[1])
	}

	// 2) Filter + hidden shown
	filtered, ok := c.Query(model.RemoteDirQuery{
		Path:       "/big",
		Filter:     "00042",
		ShowHidden: true,
		SortField:  "name",
		SortDir:    "asc",
		Offset:     0,
		Limit:      50,
	})
	if !ok || filtered.MatchCount != 1 || filtered.Items[0].Name != "file_00042.log" {
		t.Fatalf("filter mismatch: %+v", filtered)
	}

	// 3) AllMatchingPaths with exclusion
	allPaths, ok := c.AllMatchingPaths("/big", "_0004", false, map[string]struct{}{
		"/big/file_00042.log": {},
	})
	if !ok {
		t.Fatalf("expected AllMatchingPaths hit")
	}
	for _, p := range allPaths {
		if p == "/big/file_00042.log" {
			t.Fatalf("excluded path returned")
		}
	}
	if len(allPaths) != 9 { // 00040..00049 minus 00042
		t.Fatalf("expected 9 paths, got %d", len(allPaths))
	}
}

func TestDirCache_PatchMutations_And_LRU_TTL(t *testing.T) {
	c := newDirCache()
	c.maxDirs = 2
	c.ttl = 40 * time.Millisecond

	c.Put("/a", []model.Entry{
		{Name: "one.txt", Path: "/a/one.txt"},
	})
	c.PatchCreate("/a", model.Entry{Name: "two.txt", Path: "/a/two.txt"})
	c.PatchRename("/a/one.txt", "/a/renamed.txt")
	c.PatchRemove([]string{"/a/two.txt"})

	p, ok := c.Query(model.RemoteDirQuery{Path: "/a", Limit: 50})
	if !ok || p.TotalCount != 1 || p.Items[0].Name != "renamed.txt" {
		t.Fatalf("patch mutations failed: ok=%v page=%+v", ok, p)
	}

	// LRU eviction when exceeding maxDirs=2
	c.Put("/b", []model.Entry{{Name: "b", Path: "/b/b"}})
	c.Put("/c", []model.Entry{{Name: "c", Path: "/c/c"}})
	if _, ok := c.Query(model.RemoteDirQuery{Path: "/a"}); ok {
		t.Fatalf("expected /a to be evicted by LRU")
	}

	// TTL expiry
	time.Sleep(55 * time.Millisecond)
	if _, ok := c.Query(model.RemoteDirQuery{Path: "/c"}); ok {
		t.Fatalf("expected /c to expire after TTL")
	}
}
