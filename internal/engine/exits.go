package engine

import (
	"fmt"
	"math"
)

// ExitState holds the current mark-to-market state of an open TradeGroup for pure-function exit evaluation.
type ExitState struct {
	EntryNetCredit      float64 // per-share USD (>0 for credit, <0 for debit)
	CloseCost           float64 // per-share USD cost to close (>0 means paying debit to close, <0 means receiving credit)
	HasCloseQuote       bool    // true if option chain quotes for close valuation are available
	PeakProfitFrac      float64 // highest profit fraction achieved since entry (for trailing_stop / breakeven)
	UnderlyingSpot      float64 // current underlying price
	ShortPutStrikes     []float64
	ShortCallStrikes    []float64
	MaxShortAbsDelta    float64 // max |delta| among short legs
	RemainingDTE        int
	MinutesToClose      float64 // minutes remaining until NYSE session close (accounts for early-close days)
	HasTimeToClose      bool
}

// ExitDecision describes the outcome of EvaluateExitRules.
type ExitDecision struct {
	Triggered   bool
	RuleName    string
	TriggerType string
	OrderType   string // "limit" | "market" (directly from the matching ExitRuleSpec)
	CloseReason string // canonical reason stored on TradeGroup (e.g. "auto_tp", "auto_sl", "auto_trailing", "auto_breakeven", "auto_breach", "auto_delta", "auto_dte", "auto_time")
	Detail      string
}

// ProfitFraction returns the current realized-if-closed profit as a fraction of entry basis.
// For credit structures (EntryNetCredit > 0): (EntryNetCredit - CloseCost) / EntryNetCredit.
// For debit structures (EntryNetCredit < 0): (-CloseCost - (-EntryNetCredit)) / (-EntryNetCredit).
func (s ExitState) ProfitFraction() (float64, bool) {
	if !s.HasCloseQuote {
		return 0, false
	}
	basis := math.Abs(s.EntryNetCredit)
	if basis <= 1e-9 {
		return 0, false
	}
	return (s.EntryNetCredit - s.CloseCost) / basis, true
}

// EvaluateExitRules evaluates rules in declared order and returns the first triggered rule.
func EvaluateExitRules(rules []ExitRuleSpec, state ExitState) ExitDecision {
	plFrac, hasPL := state.ProfitFraction()
	peak := state.PeakProfitFrac
	if hasPL && plFrac > peak {
		peak = plFrac
	}

	for _, rule := range rules {
		t := rule.Trigger
		switch t.Type {
		case "profit_pct":
			if hasPL && plFrac >= t.Value-1e-9 {
				return ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_tp",
					Detail:      fmt.Sprintf("profit %.1f%% >= target %.1f%%", plFrac*100, t.Value*100),
				}
			}

		case "loss_pct":
			if hasPL && plFrac <= -t.Value+1e-9 {
				return ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_sl",
					Detail:      fmt.Sprintf("loss %.1f%% <= -%.1f%%", plFrac*100, t.Value*100),
				}
			}

		case "trailing_stop":
			armed := (t.ArmAt > 0 && peak >= t.ArmAt-1e-9) || (t.ArmAt <= 0 && peak > 1e-9)
			if hasPL && armed && (peak-plFrac) >= t.Value-1e-9 {
				return ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_trailing",
					Detail:      fmt.Sprintf("profit %.1f%% pulled back %.1f%% from peak %.1f%%", plFrac*100, (peak-plFrac)*100, peak*100),
				}
			}

		case "breakeven":
			if hasPL && peak >= t.ArmAt-1e-9 && plFrac <= t.Value+1e-9 {
				return ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_breakeven",
					Detail:      fmt.Sprintf("profit %.1f%% hit breakeven floor %.1f%% after peak %.1f%%", plFrac*100, t.Value*100, peak*100),
				}
			}

		case "underlying_breach":
			if state.UnderlyingSpot > 0 {
				for _, k := range state.ShortPutStrikes {
					if state.UnderlyingSpot <= k+t.Buffer+1e-9 {
						return ExitDecision{
							Triggered:   true,
							RuleName:    rule.Name,
							TriggerType: t.Type,
							OrderType:   rule.OrderType,
							CloseReason: "auto_breach",
							Detail:      fmt.Sprintf("spot %.2f <= short put %.2f + %.2f", state.UnderlyingSpot, k, t.Buffer),
						}
					}
				}
				for _, k := range state.ShortCallStrikes {
					if state.UnderlyingSpot >= k-t.Buffer-1e-9 {
						return ExitDecision{
							Triggered:   true,
							RuleName:    rule.Name,
							TriggerType: t.Type,
							OrderType:   rule.OrderType,
							CloseReason: "auto_breach",
							Detail:      fmt.Sprintf("spot %.2f >= short call %.2f - %.2f", state.UnderlyingSpot, k, t.Buffer),
						}
					}
				}
			}

		case "short_delta_gte":
			if state.MaxShortAbsDelta >= t.Value-1e-9 {
				return ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_delta",
					Detail:      fmt.Sprintf("short |delta| %.3f >= %.3f", state.MaxShortAbsDelta, t.Value),
				}
			}

		case "dte_lte":
			if float64(state.RemainingDTE) <= t.Value+1e-9 {
				return ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_dte",
					Detail:      fmt.Sprintf("DTE %d <= %.0f", state.RemainingDTE, t.Value),
				}
			}

		case "time_before_close":
			if state.HasTimeToClose && state.MinutesToClose <= t.Value+1e-9 {
				return ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_time",
					Detail:      fmt.Sprintf("%.1fm to close <= %.0fm", state.MinutesToClose, t.Value),
				}
			}
		}
	}

	return ExitDecision{}
}
