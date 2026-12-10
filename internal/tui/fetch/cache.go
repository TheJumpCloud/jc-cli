package fetch

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// CacheEntry holds cached data with expiry.
type CacheEntry struct {
	Data      []json.RawMessage
	FetchedAt time.Time
	TTL       time.Duration
}

// IsExpired returns true if the entry has exceeded its TTL.
func (e *CacheEntry) IsExpired() bool {
	return time.Since(e.FetchedAt) > e.TTL
}

// Cache is an in-memory session cache for API responses.
type Cache struct {
	mu      sync.RWMutex
	entries map[string]*CacheEntry
	pages   map[PageKey]PageEntry
	latest  map[PageKey]int64
	epoch   uint64
}

// NewCache creates an empty cache.
func NewCache() *Cache {
	return &Cache{entries: make(map[string]*CacheEntry), pages: make(map[PageKey]PageEntry)}
}

// Get retrieves a cached entry if it exists and hasn't expired.
func (c *Cache) Get(key string) ([]json.RawMessage, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[key]
	if !ok || entry.IsExpired() {
		return nil, false
	}
	return copyRows(entry.Data), true
}

// Set stores data in the cache with the given TTL.
func (c *Cache) Set(key string, data []json.RawMessage, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = &CacheEntry{
		Data:      copyRows(data),
		FetchedAt: time.Now(),
		TTL:       ttl,
	}
}

// Invalidate removes a specific key from the cache.
func (c *Cache) Invalidate(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.epoch++
	delete(c.entries, key)
}

// InvalidateResource removes all cache entries whose key contains the given
// resource key as a component. Cache keys use colon-delimited segments like
// "v1:<resource>:<endpoint>:<opts>", so this matches on ":<resource>:".
func (c *Cache) InvalidateResource(resourceKey string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.epoch++
	for key := range c.pages {
		if key.Resource == resourceKey || key.Kind == "association" || key.Resource == "dashboard" {
			delete(c.pages, key)
		}
	}
	needle := ":" + resourceKey + ":"
	for k := range c.entries {
		if strings.Contains(k, needle) {
			delete(c.entries, k)
		}
	}
}

// Clear removes all entries from the cache.
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.epoch++
	c.entries = make(map[string]*CacheEntry)
	c.pages = make(map[PageKey]PageEntry)
	c.latest = nil
}
