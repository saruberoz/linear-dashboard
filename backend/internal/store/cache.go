package store

import "sync"

// readCache keeps the results of the small reads every page load repeats: sync
// status, the pending-change count and the dashboard list. Only this process
// writes to the database, so a result stays right until this Store writes, and
// every write method drops them all by calling changed when it returns.
type readCache struct {
	mu   sync.Mutex
	gen  uint64
	vals map[string]any
}

func (c *readCache) changed() {
	c.mu.Lock()
	c.gen++
	c.vals = nil
	c.mu.Unlock()
}

// cached returns the stored result for key, or runs read and stores what it
// returns. A result is not stored if a write finished while read ran, since
// read may have seen the database from before that write.
func cached[T any](c *readCache, key string, read func() (T, error)) (T, error) {
	c.mu.Lock()
	if v, ok := c.vals[key]; ok {
		c.mu.Unlock()
		return v.(T), nil
	}
	gen := c.gen
	c.mu.Unlock()
	v, err := read()
	if err != nil {
		return v, err
	}
	c.mu.Lock()
	if c.gen == gen {
		if c.vals == nil {
			c.vals = map[string]any{}
		}
		c.vals[key] = v
	}
	c.mu.Unlock()
	return v, nil
}
