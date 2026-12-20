package marketclock

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultFOMCCalendarURL is the Federal Reserve's official FOMC meeting calendar page.
const DefaultFOMCCalendarURL = "https://www.federalreserve.gov/monetarypolicy/fomccalendars.htm"

var supportedEventTypes = []string{"FOMC"}

// MarketEvent describes a scheduled market-moving release in US Eastern time.
// Date is the release/decision date YYYY-MM-DD; TimeET is HH:MM in America/New_York.
type MarketEvent struct {
	Date   string `json:"date"`
	TimeET string `json:"time_et"`
	Status string `json:"status,omitempty"`
}

type eventCalendar struct {
	EventType     string        `json:"event_type"`
	Name          string        `json:"name"`
	CoverageStart string        `json:"coverage_start"`
	CoverageEnd   string        `json:"coverage_end"`
	Source        string        `json:"source"`
	FetchedAt     string        `json:"fetched_at"`
	Events        []MarketEvent `json:"events"`
}

// EventCalendarStatus is the public summary of the currently synced event calendar.
type EventCalendarStatus struct {
	EventType     string `json:"event_type"`
	Name          string `json:"name"`
	Source        string `json:"source"`
	CoverageStart string `json:"coverage_start"`
	CoverageEnd   string `json:"coverage_end"`
	FetchedAt     string `json:"fetched_at"`
	EventCount    int    `json:"event_count"`
}

var (
	eventCalendarMu sync.RWMutex
	eventCalendars  = map[string]*eventCalendar{}
)

func parseEventCalendarJSON(raw []byte) (*eventCalendar, error) {
	cal := &eventCalendar{}
	if err := json.Unmarshal(raw, cal); err != nil {
		return nil, err
	}
	cal.EventType = strings.ToUpper(strings.TrimSpace(cal.EventType))
	if cal.EventType == "" {
		return nil, fmt.Errorf("event_type is required")
	}
	cal.Name = strings.TrimSpace(cal.Name)
	cal.Source = strings.TrimSpace(cal.Source)
	cal.FetchedAt = strings.TrimSpace(cal.FetchedAt)
	cal.CoverageStart = strings.TrimSpace(cal.CoverageStart)
	cal.CoverageEnd = strings.TrimSpace(cal.CoverageEnd)
	if _, err := time.Parse("2006-01-02", cal.CoverageStart); err != nil {
		return nil, fmt.Errorf("invalid coverage_start %q: %w", cal.CoverageStart, err)
	}
	if _, err := time.Parse("2006-01-02", cal.CoverageEnd); err != nil {
		return nil, fmt.Errorf("invalid coverage_end %q: %w", cal.CoverageEnd, err)
	}
	if cal.CoverageEnd < cal.CoverageStart {
		return nil, fmt.Errorf("coverage_end %s precedes coverage_start %s", cal.CoverageEnd, cal.CoverageStart)
	}
	if len(cal.Events) == 0 {
		return nil, fmt.Errorf("calendar %s has no events", cal.EventType)
	}
	seen := make(map[string]struct{}, len(cal.Events))
	for i := range cal.Events {
		ev := &cal.Events[i]
		ev.Date = strings.TrimSpace(ev.Date)
		ev.TimeET = strings.TrimSpace(ev.TimeET)
		ev.Status = strings.ToLower(strings.TrimSpace(ev.Status))
		if _, err := time.Parse("2006-01-02", ev.Date); err != nil {
			return nil, fmt.Errorf("invalid event date %q: %w", ev.Date, err)
		}
		if _, _, ok := parseEventClock(ev.TimeET); !ok {
			return nil, fmt.Errorf("invalid event time_et %q for %s", ev.TimeET, ev.Date)
		}
		if _, dup := seen[ev.Date]; dup {
			return nil, fmt.Errorf("duplicate event date %s", ev.Date)
		}
		seen[ev.Date] = struct{}{}
	}
	sort.Slice(cal.Events, func(i, j int) bool {
		return cal.Events[i].Date < cal.Events[j].Date
	})
	return cal, nil
}

func loadedEventCalendar(eventType string) *eventCalendar {
	normalized := strings.ToUpper(strings.TrimSpace(eventType))
	eventCalendarMu.RLock()
	cal := eventCalendars[normalized]
	eventCalendarMu.RUnlock()
	return cal
}

// SetEventCalendar validates and installs a synced event calendar JSON snapshot
// as the active runtime calendar for its event_type.
func SetEventCalendar(raw []byte) (EventCalendarStatus, error) {
	cal, err := parseEventCalendarJSON(raw)
	if err != nil {
		return EventCalendarStatus{}, err
	}
	eventCalendarMu.Lock()
	eventCalendars[cal.EventType] = cal
	eventCalendarMu.Unlock()
	return statusFromCalendar(cal), nil
}

// ClearEventCalendar removes the loaded calendar for eventType.
func ClearEventCalendar(eventType string) {
	normalized := strings.ToUpper(strings.TrimSpace(eventType))
	eventCalendarMu.Lock()
	delete(eventCalendars, normalized)
	eventCalendarMu.Unlock()
}

// SupportedEventTypes returns the normalized event types supported by event_blackout filters.
func SupportedEventTypes() []string {
	out := make([]string, len(supportedEventTypes))
	copy(out, supportedEventTypes)
	return out
}

// IsSupportedEventType reports whether eventType is supported by event_blackout filters.
func IsSupportedEventType(eventType string) bool {
	normalized := strings.ToUpper(strings.TrimSpace(eventType))
	for _, t := range supportedEventTypes {
		if t == normalized {
			return true
		}
	}
	return false
}

// EventCalendarSummary returns the public status for the currently synced calendar of eventType,
// or nil if that calendar has not been synced yet.
func EventCalendarSummary(eventType string) *EventCalendarStatus {
	cal := loadedEventCalendar(eventType)
	if cal == nil {
		return nil
	}
	status := statusFromCalendar(cal)
	return &status
}

func statusFromCalendar(cal *eventCalendar) EventCalendarStatus {
	return EventCalendarStatus{
		EventType:     cal.EventType,
		Name:          cal.Name,
		Source:        cal.Source,
		CoverageStart: cal.CoverageStart,
		CoverageEnd:   cal.CoverageEnd,
		FetchedAt:     cal.FetchedAt,
		EventCount:    len(cal.Events),
	}
}

// EventConflictsWithHolding reports whether any scheduled event date falls inside
// the inclusive holding date range [entry, holdingEnd] in America/New_York.
// Missing calendars or out-of-coverage dates fail closed (blocked=true) so missing
// schedules are never silently treated as event-free.
func EventConflictsWithHolding(eventType string, entry, holdingEnd time.Time) (blocked bool, reason string) {
	normalized := strings.ToUpper(strings.TrimSpace(eventType))
	if !IsSupportedEventType(normalized) {
		return true, fmt.Sprintf("unsupported event type %q", normalized)
	}
	cal := loadedEventCalendar(normalized)
	if cal == nil {
		return true, fmt.Sprintf("%s event calendar not synced; sync in Settings or call event_calendar_sync", normalized)
	}

	loc := NYLocation()
	entryDate := entry.In(loc).Format("2006-01-02")
	endDate := holdingEnd.In(loc).Format("2006-01-02")
	if endDate < entryDate {
		return true, fmt.Sprintf("invalid holding date range: expiration %s precedes entry %s", endDate, entryDate)
	}
	if entryDate < cal.CoverageStart || entryDate > cal.CoverageEnd || endDate < cal.CoverageStart || endDate > cal.CoverageEnd {
		return true, fmt.Sprintf("%s event calendar coverage is %s..%s (holding window %s..%s outside coverage)", normalized, cal.CoverageStart, cal.CoverageEnd, entryDate, endDate)
	}

	for _, ev := range cal.Events {
		if ev.Date >= entryDate && ev.Date <= endDate {
			return true, fmt.Sprintf("%s on %s overlaps holding window %s..%s", normalized, ev.Date, entryDate, endDate)
		}
	}
	return false, ""
}

func parseEventClock(hhmm string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	if len(parts) != 2 || len(parts[0]) < 1 || len(parts[0]) > 2 || len(parts[1]) != 2 {
		return 0, 0, false
	}
	h, m := 0, 0
	for _, ch := range parts[0] {
		if ch < '0' || ch > '9' {
			return 0, 0, false
		}
		h = h*10 + int(ch-'0')
	}
	for _, ch := range parts[1] {
		if ch < '0' || ch > '9' {
			return 0, 0, false
		}
		m = m*10 + int(ch-'0')
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}
