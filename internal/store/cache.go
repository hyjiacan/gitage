package store

import (
	"container/list"
	"sync"
)

// Cache is a concurrency-safe LRU cache whose entries are tied to generation counters.
// Deleting or bumping a generation makes all entries bound to it invalid.
type Cache struct {
	mu    sync.Mutex
	max   int
	ll    *list.List
	items map[string]*list.Element
	gens  map[string]uint64
}

type cacheEntry struct {
	key    string
	value  any
	genKey string
	gen    uint64
}

// NewCache creates a cache with the given capacity (defaults to 2048).
func NewCache(max int) *Cache {
	if max <= 0 {
		max = 2048
	}
	return &Cache{
		max:   max,
		ll:    list.New(),
		items: make(map[string]*list.Element, 64),
		gens:  make(map[string]uint64),
	}
}

// Gen returns the current generation for genKey.
func (c *Cache) Gen(genKey string) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gens[genKey]
}

// Bump increments generations for the supplied keys.
func (c *Cache) Bump(genKeys ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range genKeys {
		c.gens[k]++
	}
}

// Get returns a cached value if still valid for its generation.
func (c *Cache) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	ent := el.Value.(*cacheEntry)
	if c.gens[ent.genKey] != ent.gen {
		c.removeElement(el)
		return nil, false
	}
	c.ll.MoveToFront(el)
	return ent.value, true
}

// Set stores a value bound to the current generation of genKey.
func (c *Cache) Set(key string, value any, genKey string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	gen := c.gens[genKey]
	if el, ok := c.items[key]; ok {
		ent := el.Value.(*cacheEntry)
		ent.value = value
		ent.genKey = genKey
		ent.gen = gen
		c.ll.MoveToFront(el)
		return
	}
	el := c.ll.PushFront(&cacheEntry{key: key, value: value, genKey: genKey, gen: gen})
	c.items[key] = el
	for c.ll.Len() > c.max {
		c.removeElement(c.ll.Back())
	}
}

// SetExplicit stores a value with an explicit generation marker (e.g. HEAD commit).
func (c *Cache) SetExplicit(key string, value any, genKey string, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		ent := el.Value.(*cacheEntry)
		ent.value = value
		ent.genKey = genKey
		ent.gen = gen
		c.ll.MoveToFront(el)
		return
	}
	el := c.ll.PushFront(&cacheEntry{key: key, value: value, genKey: genKey, gen: gen})
	c.items[key] = el
	for c.ll.Len() > c.max {
		c.removeElement(c.ll.Back())
	}
}

// GetExplicit returns a cached value if its explicit marker matches gen.
func (c *Cache) GetExplicit(key, genKey string, gen uint64) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	ent := el.Value.(*cacheEntry)
	if ent.genKey != genKey || ent.gen != gen {
		return nil, false
	}
	c.ll.MoveToFront(el)
	return ent.value, true
}

// Delete removes a key.
func (c *Cache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.removeElement(el)
	}
}

// Clear removes all entries (generations are kept).
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll.Init()
	c.items = make(map[string]*list.Element, 64)
}

// Len returns the number of cached entries.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

func (c *Cache) removeElement(el *list.Element) {
	if el == nil {
		return
	}
	ent := el.Value.(*cacheEntry)
	delete(c.items, ent.key)
	c.ll.Remove(el)
}
