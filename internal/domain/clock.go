package domain

import (
	"sync"
	"time"
)

// Clock provides a thread-safe virtual clock for accelerated strategy replay.
type Clock struct {
	mu  sync.RWMutex
	now time.Time
}

// NewClock creates a Clock initialized to start (or time.Now() if start is zero).
func NewClock(start time.Time) *Clock {
	if start.IsZero() {
		start = time.Now()
	}
	return &Clock{now: start}
}

// Now returns the current virtual timestamp.
func (c *Clock) Now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.now
}

// Set advances or sets the virtual timestamp.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}
