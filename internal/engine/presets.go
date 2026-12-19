package engine

import (
	"fmt"
	"strings"
)

// PresetInfo describes a built-in strategy preset template for UI and MCP discovery.
type PresetInfo struct {
	Name        string       `json:"name"`
	Label       string       `json:"label"`
	Description string       `json:"description"`
	DefaultSpec StrategySpec `json:"default_spec"`
}

// PresetOptions parameterizes BuildPreset with common quick-start knobs.
type PresetOptions struct {
	Symbols      []string
	MinDTE       int
	MaxDTE       int
	FarMinDTE    int // for calendar_spread long leg
	FarMaxDTE    int // for calendar_spread long leg
	MinDelta     float64
	MaxDelta     float64
	CallMinDelta float64 // optional asymmetric call delta for iron_condor
	CallMaxDelta float64
	WingWidth    float64
	MaxTolerance float64
}

// BuildPreset generates a valid, normalized StrategySpec for a named option structure preset.
func BuildPreset(name string, opts PresetOptions) (StrategySpec, error) {
	if len(opts.Symbols) == 0 {
		opts.Symbols = []string{"SPY"}
	}
	if opts.WingWidth <= 0 {
		opts.WingWidth = 5
	}
	if opts.MinDelta == 0 && opts.MaxDelta == 0 {
		opts.MinDelta = 0.15
		opts.MaxDelta = 0.25
	}
	dte := DTERange{Min: opts.MinDTE, Max: opts.MaxDTE}

	base := StrategySpec{
		Symbols: opts.Symbols,
		Schedule: ScheduleSpec{
			Mode:       "fixed_times",
			FixedTimes: []string{"10:30"},
		},
		Constraints: CandidatePolicy{
			RankBy: RankRiskAdjusted,
		},
		Sizing: SizingSpec{
			Mode:     "fixed",
			Quantity: 1,
		},
		Entry: EntrySpec{
			OrderType:     "limit",
			ValuationMode: ValuationMid,
		},
		MaxOpenPositions: 1,
	}

	switch strings.ToLower(strings.TrimSpace(name)) {
	case "csp":
		base.Legs = []LegSpec{
			{
				ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: opts.MinDelta, MaxDelta: opts.MaxDelta},
			},
		}
	case "cc":
		base.Legs = []LegSpec{
			{
				ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: opts.MinDelta, MaxDelta: opts.MaxDelta},
			},
		}
		base.Constraints.RankBy = RankTargetFit
	case "bull_put_spread":
		base.Legs = []LegSpec{
			{
				ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: opts.MinDelta, MaxDelta: opts.MaxDelta},
			},
			{
				ID: "long_put", Side: "buy", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_put", StrikeOffset: -opts.WingWidth, MaxTolerance: opts.MaxTolerance},
			},
		}
	case "bear_call_spread":
		base.Legs = []LegSpec{
			{
				ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: opts.MinDelta, MaxDelta: opts.MaxDelta},
			},
			{
				ID: "long_call", Side: "buy", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: opts.WingWidth, MaxTolerance: opts.MaxTolerance},
			},
		}
	case "bull_call_spread":
		base.Legs = []LegSpec{
			{
				ID: "long_call", Side: "buy", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: 0.45, MaxDelta: 0.60},
			},
			{
				ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "long_call", StrikeOffset: opts.WingWidth, MaxTolerance: opts.MaxTolerance},
			},
		}
	case "bear_put_spread":
		base.Legs = []LegSpec{
			{
				ID: "long_put", Side: "buy", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: 0.45, MaxDelta: 0.60},
			},
			{
				ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "long_put", StrikeOffset: -opts.WingWidth, MaxTolerance: opts.MaxTolerance},
			},
		}
	case "iron_condor":
		cMin, cMax := opts.CallMinDelta, opts.CallMaxDelta
		if cMin == 0 && cMax == 0 {
			cMin, cMax = opts.MinDelta, opts.MaxDelta
		}
		base.Legs = []LegSpec{
			{
				ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: opts.MinDelta, MaxDelta: opts.MaxDelta},
			},
			{
				ID: "long_put", Side: "buy", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_put", StrikeOffset: -opts.WingWidth, MaxTolerance: opts.MaxTolerance},
			},
			{
				ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: cMin, MaxDelta: cMax},
			},
			{
				ID: "long_call", Side: "buy", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: opts.WingWidth, MaxTolerance: opts.MaxTolerance},
			},
		}
		base.Constraints.RankBy = RankTargetFit
	case "iron_butterfly":
		base.Legs = []LegSpec{
			{
				ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "atm"},
			},
			{
				ID: "long_put", Side: "buy", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_put", StrikeOffset: -opts.WingWidth, MaxTolerance: opts.MaxTolerance},
			},
			{
				ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "atm"},
			},
			{
				ID: "long_call", Side: "buy", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: opts.WingWidth, MaxTolerance: opts.MaxTolerance},
			},
		}
		base.Constraints.RankBy = RankTargetFit
	case "strangle":
		base.Legs = []LegSpec{
			{
				ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: opts.MinDelta, MaxDelta: opts.MaxDelta},
			},
			{
				ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "delta", MinDelta: opts.MinDelta, MaxDelta: opts.MaxDelta},
			},
		}
	case "straddle":
		base.Legs = []LegSpec{
			{
				ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "atm"},
			},
			{
				ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "atm"},
			},
		}
	case "calendar_spread":
		farMin, farMax := opts.FarMinDTE, opts.FarMaxDTE
		if farMin == 0 && farMax == 0 {
			farMin = opts.MaxDTE + 7
			farMax = opts.MaxDTE + 14
		}
		base.Legs = []LegSpec{
			{
				ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: dte,
				Selector: LegSelector{Mode: "atm"},
			},
			{
				ID: "long_call", Side: "buy", Right: "call", QtyRatio: 1, DTE: DTERange{Min: farMin, Max: farMax},
				Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: 0, MaxTolerance: opts.MaxTolerance},
			},
		}
	default:
		return StrategySpec{}, fmt.Errorf("unknown preset %q", name)
	}

	return NormalizeSpec(base), nil
}

// ListPresets returns all built-in strategy presets with default specs.
func ListPresets() []PresetInfo {
	defs := []struct {
		name, label, desc string
		opts              PresetOptions
	}{
		{"bull_put_spread", "Bull Put Spread", "Credit vertical selling an OTM put and buying a lower protective put.", PresetOptions{MinDTE: 0, MaxDTE: 0, MinDelta: 0.15, MaxDelta: 0.25, WingWidth: 5}},
		{"bear_call_spread", "Bear Call Spread", "Credit vertical selling an OTM call and buying a higher protective call.", PresetOptions{MinDTE: 0, MaxDTE: 0, MinDelta: 0.15, MaxDelta: 0.25, WingWidth: 5}},
		{"iron_condor", "Iron Condor", "Four-leg credit structure with independent put and call short deltas and wings.", PresetOptions{MinDTE: 0, MaxDTE: 0, MinDelta: 0.12, MaxDelta: 0.20, WingWidth: 5}},
		{"iron_butterfly", "Iron Butterfly", "ATM short straddle hedged with fixed-width protective wings.", PresetOptions{MinDTE: 0, MaxDTE: 0, WingWidth: 5}},
		{"csp", "Cash-Secured Put", "Single-leg short put backed by cash collateral.", PresetOptions{MinDTE: 7, MaxDTE: 45, MinDelta: 0.20, MaxDelta: 0.30}},
		{"cc", "Covered Call", "Single-leg short call written against held stock shares.", PresetOptions{MinDTE: 7, MaxDTE: 45, MinDelta: 0.20, MaxDelta: 0.30}},
		{"bull_call_spread", "Bull Call Spread (Debit)", "Debit vertical buying an ITM/ATM call and selling a higher OTM call.", PresetOptions{MinDTE: 0, MaxDTE: 0, WingWidth: 5}},
		{"bear_put_spread", "Bear Put Spread (Debit)", "Debit vertical buying an ITM/ATM put and selling a lower OTM put.", PresetOptions{MinDTE: 0, MaxDTE: 0, WingWidth: 5}},
		{"strangle", "Short Strangle", "Undefined-risk short OTM put and short OTM call.", PresetOptions{MinDTE: 0, MaxDTE: 0, MinDelta: 0.12, MaxDelta: 0.18}},
		{"straddle", "Short Straddle", "Undefined-risk ATM short put and ATM short call.", PresetOptions{MinDTE: 0, MaxDTE: 0}},
		{"calendar_spread", "Calendar Spread", "Cross-expiration ATM spread selling near-term and buying far-term.", PresetOptions{MinDTE: 0, MaxDTE: 0, FarMinDTE: 7, FarMaxDTE: 14}},
	}
	out := make([]PresetInfo, 0, len(defs))
	for _, d := range defs {
		spec, _ := BuildPreset(d.name, d.opts)
		out = append(out, PresetInfo{
			Name:        d.name,
			Label:       d.label,
			Description: d.desc,
			DefaultSpec: spec,
		})
	}
	return out
}
