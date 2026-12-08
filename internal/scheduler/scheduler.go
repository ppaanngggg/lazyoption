package scheduler

import (
	"log"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

// Scheduler manages recurring tasks anchored to US Eastern (America/New_York) market time.
type Scheduler struct {
	cron    *cron.Cron
	mu      sync.Mutex
	entries map[string]cron.EntryID
}

// New creates a Scheduler bound to America/New_York (falling back to UTC-5 if tzdata is unavailable).
func New() *Scheduler {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		log.Printf("warning: failed to load America/New_York timezone (%v); using fixed EST (-05:00)", err)
		loc = time.FixedZone("EST", -5*3600)
	}
	return &Scheduler{
		cron:    cron.New(cron.WithLocation(loc)),
		entries: make(map[string]cron.EntryID),
	}
}

// AddFunc registers a cron expression (5-field) job.
func (s *Scheduler) AddFunc(spec string, cmd func()) (cron.EntryID, error) {
	return s.cron.AddFunc(spec, cmd)
}

// ReplaceFunc registers or replaces a keyed cron job atomically.
func (s *Scheduler) ReplaceFunc(key, spec string, cmd func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	id, err := s.cron.AddFunc(spec, cmd)
	if err != nil {
		return err
	}
	if oldID, ok := s.entries[key]; ok {
		s.cron.Remove(oldID)
	}
	s.entries[key] = id
	return nil
}

// RemoveFunc removes a keyed cron job if present.
func (s *Scheduler) RemoveFunc(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id, ok := s.entries[key]; ok {
		s.cron.Remove(id)
		delete(s.entries, key)
	}
}

// Start begins running scheduled jobs in the background.
func (s *Scheduler) Start() {
	s.cron.Start()
}

// Stop gracefully stops the scheduler and waits for running jobs to finish.
func (s *Scheduler) Stop() {
	ctx := s.cron.Stop()
	<-ctx.Done()
}
