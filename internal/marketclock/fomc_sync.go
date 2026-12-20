package marketclock

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	fomcYearHeadingRe = regexp.MustCompile(`(?is)<h4[^>]*>\s*<a[^>]*>\s*(\d{4})\s+FOMC Meetings\s*</a>\s*</h4>`)
	fomcMeetingPairRe = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*fomc-meeting__month[^"]*"[^>]*>\s*<strong>\s*([^<]+?)\s*</strong>\s*</div>\s*<div[^>]*class="[^"]*fomc-meeting__date[^"]*"[^>]*>\s*([^<]+?)\s*</div>`)
	fomcDayRangeRe    = regexp.MustCompile(`^(\d{1,2})(?:\s*-\s*(\d{1,2}))?$`)
	fomcNoteRe        = regexp.MustCompile(`(?is)<p>\s*Note:\s*A two-day meeting is scheduled for\s+([A-Za-z]+)\s+(\d{1,2})\s*-\s*(\d{1,2}),\s*(\d{4})\s*\.`)
)

// FetchFOMCCalendarJSON downloads the official Federal Reserve FOMC calendar page and
// converts it into the normalized event calendar JSON schema.
func FetchFOMCCalendarJSON(ctx context.Context, client *http.Client, sourceURL string, now time.Time) ([]byte, error) {
	if strings.TrimSpace(sourceURL) == "" {
		sourceURL = DefaultFOMCCalendarURL
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	if now.IsZero() {
		now = time.Now()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create FOMC calendar request: %w", err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("User-Agent", "LazyOption-FOMCCalendarSync/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch FOMC calendar: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read FOMC calendar: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("FOMC calendar HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	cal, err := parseFOMCCalendarHTML(body, sourceURL, now)
	if err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(cal, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal FOMC calendar: %w", err)
	}
	return append(out, '\n'), nil
}

func parseFOMCCalendarHTML(raw []byte, sourceURL string, now time.Time) (*eventCalendar, error) {
	html := string(raw)
	headings := fomcYearHeadingRe.FindAllStringSubmatchIndex(html, -1)
	if len(headings) == 0 {
		return nil, fmt.Errorf("no FOMC meeting year headings found in official page")
	}
	nowET := now.In(NYLocation())
	today := nowET.Format("2006-01-02")
	eventsByDate := make(map[string]MarketEvent)
	minPanelYear, maxPanelYear := 0, 0
	coverageStart, coverageEnd := "", ""
	recordPanelEvent := func(ev MarketEvent) {
		eventsByDate[ev.Date] = ev
		y, _ := strconv.Atoi(ev.Date[:4])
		if minPanelYear == 0 || y < minPanelYear {
			minPanelYear = y
		}
		if y > maxPanelYear {
			maxPanelYear = y
		}
	}

	for i, h := range headings {
		year, err := strconv.Atoi(html[h[2]:h[3]])
		if err != nil {
			continue
		}
		sectionStart := h[1]
		sectionEnd := len(html)
		if i+1 < len(headings) {
			sectionEnd = headings[i+1][0]
		}
		section := html[sectionStart:sectionEnd]
		pairs := fomcMeetingPairRe.FindAllStringSubmatchIndex(section, -1)
		for j, p := range pairs {
			monthLabel := strings.TrimSpace(section[p[2]:p[3]])
			dateLabel := strings.TrimSpace(section[p[4]:p[5]])
			segEnd := len(section)
			if j+1 < len(pairs) {
				segEnd = pairs[j+1][0]
			}
			seg := section[p[0]:segEnd]
			segLower := strings.ToLower(seg)
			if strings.Contains(segLower, "monetary policy strategy meeting") || strings.Contains(segLower, "notation vote") {
				continue
			}
			ev, err := buildFOMCEvent(year, monthLabel, dateLabel, today)
			if err != nil {
				return nil, fmt.Errorf("parse FOMC %d %q %q: %w", year, monthLabel, dateLabel, err)
			}
			recordPanelEvent(ev)
		}
	}

	if minPanelYear > 0 {
		coverageStart = fmt.Sprintf("%04d-01-01", minPanelYear)
		coverageEnd = fmt.Sprintf("%04d-12-31", maxPanelYear)
	}

	// The official page also notes the next year's January meeting outside the year panels.
	// That note only guarantees coverage through the end of that noted month, not the full year.
	if note := fomcNoteRe.FindStringSubmatch(html); len(note) == 5 {
		year, err := strconv.Atoi(note[4])
		if err == nil {
			dateLabel := note[2] + "-" + note[3]
			if ev, pErr := buildFOMCEvent(year, note[1], dateLabel, today); pErr == nil {
				if _, exists := eventsByDate[ev.Date]; !exists {
					eventsByDate[ev.Date] = ev
					if parsed, tErr := time.Parse("2006-01-02", ev.Date); tErr == nil {
						monthStart := time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
						monthEnd := time.Date(parsed.Year(), parsed.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
						if coverageStart == "" || monthStart < coverageStart {
							coverageStart = monthStart
						}
						if coverageEnd == "" || monthEnd > coverageEnd {
							coverageEnd = monthEnd
						}
					}
				}
			}
		}
	}

	if len(eventsByDate) == 0 {
		return nil, fmt.Errorf("no FOMC decision events parsed from official page")
	}
	events := make([]MarketEvent, 0, len(eventsByDate))
	for _, ev := range eventsByDate {
		events = append(events, ev)
	}
	// parseEventCalendarJSON sorts and validates events.
	rawCal, err := json.Marshal(eventCalendar{
		EventType:     "FOMC",
		Name:          "FOMC Rate Decision",
		CoverageStart: coverageStart,
		CoverageEnd:   coverageEnd,
		Source:        sourceURL,
		FetchedAt:     now.UTC().Format(time.RFC3339),
		Events:        events,
	})
	if err != nil {
		return nil, err
	}
	return parseEventCalendarJSON(rawCal)
}

func buildFOMCEvent(year int, monthLabel, dateLabel, today string) (MarketEvent, error) {
	parts := strings.Split(monthLabel, "/")
	monthName := strings.TrimSpace(parts[0])
	startMonth, err := parseMonthName(monthName)
	if err != nil {
		return MarketEvent{}, err
	}
	cleanDate := strings.TrimSpace(strings.TrimRight(dateLabel, "* "))
	m := fomcDayRangeRe.FindStringSubmatch(cleanDate)
	if len(m) != 3 {
		return MarketEvent{}, fmt.Errorf("unsupported meeting date range %q", dateLabel)
	}
	startDay, err := strconv.Atoi(m[1])
	if err != nil {
		return MarketEvent{}, err
	}
	endDay := startDay
	if strings.TrimSpace(m[2]) != "" {
		endDay, err = strconv.Atoi(m[2])
		if err != nil {
			return MarketEvent{}, err
		}
	}
	endMonth := startMonth
	endYear := year
	if endDay < startDay {
		endMonth++
		if endMonth > time.December {
			endMonth = time.January
			endYear++
		}
	}
	if startDay < 1 || startDay > 31 || endDay < 1 || endDay > 31 {
		return MarketEvent{}, fmt.Errorf("invalid meeting days %d-%d", startDay, endDay)
	}
	// Validate the constructed date (e.g., reject Feb 31).
	decision := time.Date(endYear, endMonth, endDay, 0, 0, 0, 0, time.UTC)
	if decision.Month() != endMonth || decision.Day() != endDay {
		return MarketEvent{}, fmt.Errorf("invalid decision date %04d-%02d-%02d", endYear, endMonth, endDay)
	}
	dateStr := decision.Format("2006-01-02")
	status := "tentative"
	if dateStr <= today {
		status = "confirmed"
	}
	return MarketEvent{Date: dateStr, TimeET: "14:00", Status: status}, nil
}

func parseMonthName(name string) (time.Month, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "january", "jan":
		return time.January, nil
	case "february", "feb":
		return time.February, nil
	case "march", "mar":
		return time.March, nil
	case "april", "apr":
		return time.April, nil
	case "may":
		return time.May, nil
	case "june", "jun":
		return time.June, nil
	case "july", "jul":
		return time.July, nil
	case "august", "aug":
		return time.August, nil
	case "september", "sep", "sept":
		return time.September, nil
	case "october", "oct":
		return time.October, nil
	case "november", "nov":
		return time.November, nil
	case "december", "dec":
		return time.December, nil
	default:
		return 0, fmt.Errorf("unknown month %q", name)
	}
}
