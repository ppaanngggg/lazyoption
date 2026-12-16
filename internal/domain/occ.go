package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// OCCContract represents the parsed components of an OCC option symbol.
type OCCContract struct {
	Underlying string
	Expiration string // YYYY-MM-DD
	OptionType string // "put" or "call"
	Strike     float64
}

// ParseOCC parses either a standard 21-char OCC symbol (e.g. "SPY   260515P00500000")
// or a compact OCC symbol without spaces (e.g. "SPY260515P00500000").
func ParseOCC(symbol string) (OCCContract, error) {
	s := strings.TrimSpace(symbol)
	if len(s) < 16 {
		return OCCContract{}, fmt.Errorf("invalid OCC symbol %q: too short", symbol)
	}

	tail := s[len(s)-15:]
	underlying := strings.ToUpper(strings.TrimSpace(s[:len(s)-15]))
	if underlying == "" {
		return OCCContract{}, fmt.Errorf("invalid OCC symbol %q: empty underlying", symbol)
	}

	datePart := tail[:6]
	cp := tail[6]
	strikePart := tail[7:]

	expTime, err := time.Parse("060102", datePart)
	if err != nil {
		return OCCContract{}, fmt.Errorf("invalid OCC expiration in %q: %w", symbol, err)
	}

	var optType string
	switch cp {
	case 'C', 'c':
		optType = "call"
	case 'P', 'p':
		optType = "put"
	default:
		return OCCContract{}, fmt.Errorf("invalid OCC option type %q in %q", string(cp), symbol)
	}

	strikeMilli, err := strconv.ParseInt(strikePart, 10, 64)
	if err != nil {
		return OCCContract{}, fmt.Errorf("invalid OCC strike in %q: %w", symbol, err)
	}

	return OCCContract{
		Underlying: underlying,
		Expiration: expTime.Format("2006-01-02"),
		OptionType: optType,
		Strike:     float64(strikeMilli) / 1000.0,
	}, nil
}
