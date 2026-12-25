package main

import (
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Only public, identical-for-every-reader content goes here.
type content struct {
	data    []byte
	mime    string
	status  int
	expires time.Time
}
type contentCache struct {
	mu          sync.Mutex
	generation  uint64
	entries     map[string]content
	size, limit int
	ttl         time.Duration
	loads       singleflight.Group
}

func newContentCache(limit int, ttl time.Duration) *contentCache {
	return &contentCache{limit: limit, ttl: ttl, entries: make(map[string]content)}
}
func (c *contentCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	clear(c.entries)
	c.size = 0
}
func (c *contentCache) get(key string, load func() (content, error)) (content, error) {
	c.mu.Lock()
	item, gen := c.entries[key], c.generation
	c.mu.Unlock()
	if time.Now().Before(item.expires) {
		return item, nil
	}
	v, err, _ := c.loads.Do(strconv.FormatUint(gen, 10)+":"+key, func() (any, error) {
		c.mu.Lock()
		cached := c.entries[key]
		c.mu.Unlock()
		if time.Now().Before(cached.expires) {
			return cached, nil
		}
		result, err := load()
		if err != nil || result.status != 200 || len(result.data) > c.limit {
			return result, err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		// A concurrent edit must not repopulate the cache with the old post.
		if gen == c.generation {
			c.size -= len(c.entries[key].data)
			delete(c.entries, key)
			for k, old := range c.entries {
				if c.size+len(result.data) <= c.limit && len(c.entries) < 256 {
					break
				}
				c.size -= len(old.data)
				delete(c.entries, k)
			}
			result.expires = time.Now().Add(c.ttl)
			c.entries[key] = result
			c.size += len(result.data)
		}
		return result, nil
	})
	if err != nil {
		return content{}, err
	}
	return v.(content), nil
}
