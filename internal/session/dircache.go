package session

import (
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"ftpgo/internal/model"
)

const (
	defaultDirCacheTTL    = 90 * time.Second
	maxCachedDirs         = 16
	maxCachedTotalEntries = 500_000
	defaultPageLimit      = 300
	maxPageLimit          = 1000
)

type dirViewKey struct {
	showHidden  bool
	filterLower string
	sortField   string
	sortDir     string
}

type dirCacheEntry struct {
	path        string
	entries     []model.Entry
	lowerNames  []string
	fetchedAt   time.Time
	lastAccess  time.Time
	hasView     bool
	lastKey     dirViewKey
	lastIndices []int
}

type dirCache struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxDirs    int
	maxEntries int
	totalCount int
	items      map[string]*dirCacheEntry
}

func newDirCache() *dirCache {
	return &dirCache{
		ttl:        defaultDirCacheTTL,
		maxDirs:    maxCachedDirs,
		maxEntries: maxCachedTotalEntries,
		items:      make(map[string]*dirCacheEntry),
	}
}

func cleanDirPath(p string) string {
	if p == "" {
		return "/"
	}
	return path.Clean(p)
}

func (c *dirCache) Put(p string, entries []model.Entry) {
	cp := cleanDirPath(p)
	now := time.Now()

	copied := make([]model.Entry, len(entries))
	copy(copied, entries)
	lower := make([]string, len(copied))
	for i := range copied {
		lower[i] = strings.ToLower(copied[i].Name)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if old, ok := c.items[cp]; ok {
		c.totalCount -= len(old.entries)
		delete(c.items, cp)
	}

	// Single directory exceeding maxEntries is still cached by itself if empty cache,
	// after evicting older entries.
	c.items[cp] = &dirCacheEntry{
		path:       cp,
		entries:    copied,
		lowerNames: lower,
		fetchedAt:  now,
		lastAccess: now,
	}
	c.totalCount += len(copied)
	c.evictLocked(cp)
}

func (c *dirCache) evictLocked(keepPath string) {
	for len(c.items) > c.maxDirs || (c.totalCount > c.maxEntries && len(c.items) > 1) {
		var oldestKey string
		var oldestTime time.Time
		first := true
		for k, v := range c.items {
			if k == keepPath && len(c.items) > 1 {
				continue
			}
			if first || v.lastAccess.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.lastAccess
				first = false
			}
		}
		if oldestKey == "" {
			break
		}
		c.totalCount -= len(c.items[oldestKey].entries)
		delete(c.items, oldestKey)
	}
}

func normalizeViewKey(q model.RemoteDirQuery) dirViewKey {
	field := q.SortField
	switch field {
	case "size", "mode", "modTime", "name":
	default:
		field = "name"
	}
	dir := strings.ToLower(q.SortDir)
	if dir != "desc" {
		dir = "asc"
	}
	return dirViewKey{
		showHidden:  q.ShowHidden,
		filterLower: strings.ToLower(strings.TrimSpace(q.Filter)),
		sortField:   field,
		sortDir:     dir,
	}
}

func (c *dirCache) Query(q model.RemoteDirQuery) (model.RemoteDirPage, bool) {
	cp := cleanDirPath(q.Path)
	key := normalizeViewKey(q)
	now := time.Now()

	c.mu.Lock()
	defer c.mu.Unlock()

	ce, ok := c.items[cp]
	if !ok {
		return model.RemoteDirPage{}, false
	}
	if c.ttl > 0 && now.Sub(ce.fetchedAt) > c.ttl {
		c.totalCount -= len(ce.entries)
		delete(c.items, cp)
		return model.RemoteDirPage{}, false
	}
	ce.lastAccess = now

	if !ce.hasView || ce.lastKey != key {
		ce.lastIndices = buildViewIndices(ce.entries, ce.lowerNames, key)
		ce.lastKey = key
		ce.hasView = true
	}

	matchCount := len(ce.lastIndices)
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultPageLimit
	} else if limit > maxPageLimit {
		limit = maxPageLimit
	}

	var items []model.Entry
	if offset < matchCount {
		end := offset + limit
		if end > matchCount {
			end = matchCount
		}
		items = make([]model.Entry, end-offset)
		for i, idx := range ce.lastIndices[offset:end] {
			items[i] = ce.entries[idx]
		}
	} else {
		items = []model.Entry{}
	}

	return model.RemoteDirPage{
		Path:       cp,
		TotalCount: len(ce.entries),
		MatchCount: matchCount,
		Offset:     offset,
		Items:      items,
		FromCache:  true,
	}, true
}

func buildViewIndices(entries []model.Entry, lowerNames []string, key dirViewKey) []int {
	indices := make([]int, 0, len(entries))
	for i := range entries {
		if !key.showHidden && strings.HasPrefix(entries[i].Name, ".") {
			continue
		}
		if key.filterLower != "" && !strings.Contains(lowerNames[i], key.filterLower) {
			continue
		}
		indices = append(indices, i)
	}

	// Fast path: default ascending name sort matches protocol pre-sorted order
	// only if entries came pre-sorted, but we still sort explicitly so cache
	// behaves consistently across any input order.
	desc := key.sortDir == "desc"
	sort.Slice(indices, func(a, b int) bool {
		ia, ib := indices[a], indices[b]
		ea, eb := &entries[ia], &entries[ib]
		if ea.IsDir != eb.IsDir {
			return ea.IsDir
		}
		var cmp int
		switch key.sortField {
		case "size":
			if ea.Size < eb.Size {
				cmp = -1
			} else if ea.Size > eb.Size {
				cmp = 1
			}
		case "mode":
			cmp = strings.Compare(ea.Mode, eb.Mode)
		case "modTime":
			if ea.ModTime.Before(eb.ModTime) {
				cmp = -1
			} else if ea.ModTime.After(eb.ModTime) {
				cmp = 1
			}
		default:
			cmp = strings.Compare(lowerNames[ia], lowerNames[ib])
			if cmp == 0 {
				cmp = strings.Compare(ea.Name, eb.Name)
			}
		}
		if cmp == 0 && key.sortField != "name" {
			cmp = strings.Compare(lowerNames[ia], lowerNames[ib])
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
	return indices
}

func (c *dirCache) AllMatchingPaths(p, filter string, showHidden bool, exclude map[string]struct{}) ([]string, bool) {
	cp := cleanDirPath(p)
	filterLower := strings.ToLower(strings.TrimSpace(filter))
	now := time.Now()

	c.mu.Lock()
	defer c.mu.Unlock()

	ce, ok := c.items[cp]
	if !ok {
		return nil, false
	}
	if c.ttl > 0 && now.Sub(ce.fetchedAt) > c.ttl {
		c.totalCount -= len(ce.entries)
		delete(c.items, cp)
		return nil, false
	}
	ce.lastAccess = now

	out := make([]string, 0, len(ce.entries))
	for i := range ce.entries {
		ent := &ce.entries[i]
		if !showHidden && strings.HasPrefix(ent.Name, ".") {
			continue
		}
		if filterLower != "" && !strings.Contains(ce.lowerNames[i], filterLower) {
			continue
		}
		if len(exclude) > 0 {
			if _, excluded := exclude[ent.Path]; excluded {
				continue
			}
		}
		out = append(out, ent.Path)
	}
	return out, true
}

func (c *dirCache) PatchCreate(parent string, entry model.Entry) {
	cp := cleanDirPath(parent)
	c.mu.Lock()
	defer c.mu.Unlock()

	ce, ok := c.items[cp]
	if !ok {
		return
	}
	lower := strings.ToLower(entry.Name)
	for i := range ce.entries {
		if ce.entries[i].Path == entry.Path {
			ce.entries[i] = entry
			ce.lowerNames[i] = lower
			ce.hasView = false
			ce.lastIndices = nil
			return
		}
	}
	ce.entries = append(ce.entries, entry)
	ce.lowerNames = append(ce.lowerNames, lower)
	ce.hasView = false
	ce.lastIndices = nil
	c.totalCount++
}

func (c *dirCache) PatchRename(oldPath, newPath string) {
	co := cleanDirPath(oldPath)
	cn := cleanDirPath(newPath)
	oldParent := path.Dir(co)
	newParent := path.Dir(cn)

	c.mu.Lock()
	defer c.mu.Unlock()

	if oldParent == newParent {
		if ce, ok := c.items[oldParent]; ok {
			for i := range ce.entries {
				if ce.entries[i].Path == co {
					ce.entries[i].Path = cn
					ce.entries[i].Name = path.Base(cn)
					ce.lowerNames[i] = strings.ToLower(ce.entries[i].Name)
					ce.hasView = false
					ce.lastIndices = nil
					break
				}
			}
		}
	} else {
		c.invalidateLocked(oldParent)
		c.invalidateLocked(newParent)
	}
	c.invalidatePrefixLocked(co)
}

func (c *dirCache) PatchRemove(paths []string) {
	if len(paths) == 0 {
		return
	}
	cleanSet := make(map[string]struct{}, len(paths))
	parentSet := make(map[string]struct{}, len(paths))
	cleanList := make([]string, 0, len(paths))
	for _, p := range paths {
		cp := cleanDirPath(p)
		cleanSet[cp] = struct{}{}
		parentSet[path.Dir(cp)] = struct{}{}
		cleanList = append(cleanList, cp)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	for parent := range parentSet {
		ce, ok := c.items[parent]
		if !ok {
			continue
		}
		keptEntries := ce.entries[:0]
		keptLower := ce.lowerNames[:0]
		removed := 0
		for i := range ce.entries {
			if _, drop := cleanSet[ce.entries[i].Path]; drop {
				removed++
				continue
			}
			keptEntries = append(keptEntries, ce.entries[i])
			keptLower = append(keptLower, ce.lowerNames[i])
		}
		ce.entries = keptEntries
		ce.lowerNames = keptLower
		ce.hasView = false
		ce.lastIndices = nil
		c.totalCount -= removed
	}

	for _, cp := range cleanList {
		c.invalidatePrefixLocked(cp)
	}
}

func (c *dirCache) Invalidate(p string) {
	cp := cleanDirPath(p)
	c.mu.Lock()
	c.invalidateLocked(cp)
	c.mu.Unlock()
}

func (c *dirCache) invalidateLocked(cp string) {
	if ce, ok := c.items[cp]; ok {
		c.totalCount -= len(ce.entries)
		delete(c.items, cp)
	}
}

func (c *dirCache) invalidatePrefixLocked(cp string) {
	prefix := cp + "/"
	if cp == "/" {
		prefix = "/"
	}
	for k, ce := range c.items {
		if k == cp || strings.HasPrefix(k, prefix) {
			c.totalCount -= len(ce.entries)
			delete(c.items, k)
		}
	}
}

func (c *dirCache) Clear() {
	c.mu.Lock()
	c.items = make(map[string]*dirCacheEntry)
	c.totalCount = 0
	c.mu.Unlock()
}
