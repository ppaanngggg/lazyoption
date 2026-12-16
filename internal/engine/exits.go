package engine

import (
	"fmt"
	"math"
)

// ExitState holds the current mark-to-market state of an open TradeGroup for pure-function exit evaluation.
type ExitState struct {
	EntryNetCredit   float64 // per-share USD (>0 for credit, <0 for debit)
	CloseCost        float64 // per-share USD cost to close (>0 means paying debit to close, <0 means receiving credit)
	HasCloseQuote    bool    // true if option chain quotes for close valuation are available
	CloseNaturalCost float64 // optional natural (ask-to-buy / bid-to-sell) per-share close cost
	HasCloseNatural  bool    // true if CloseNaturalCost is populated
	PeakProfitFrac   float64 // highest profit fraction achieved since entry (for trailing_stop / breakeven)
	UnderlyingSpot   float64 // current underlying price
	ShortPutStrikes  []float64
	ShortCallStrikes []float64
	MaxShortAbsDelta float64 // max |delta| among short legs
	RemainingDTE     int
	MinutesToClose   float64 // minutes remaining until NYSE session close (accounts for early-close days)
	HasTimeToClose   bool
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

// NaturalProfitFraction returns the realized-if-closed profit fraction evaluated at natural bid/ask.
func (s ExitState) NaturalProfitFraction() (float64, bool) {
	if !s.HasCloseNatural {
		return 0, false
	}
	basis := math.Abs(s.EntryNetCredit)
	if basis <= 1e-9 {
		return 0, false
	}
	return (s.EntryNetCredit - s.CloseNaturalCost) / basis, true
}

// exitRulePriority returns the urgency rank of an exit trigger type.
// Higher values take precedence when multiple exit rules trigger on the same tick.
func exitRulePriority(triggerType string) int {
	switch triggerType {
	case "time_before_close", "dte_lte":
		return 4
	case "loss_pct", "underlying_breach", "short_delta_gte":
		return 3
	case "trailing_stop", "breakeven":
		return 2
	case "profit_pct":
		return 1
	default:
		return 0
	}
}

// EvaluateExitRules evaluates all rules and returns the highest-urgency triggered rule.
// Priority order: time_before_close / dte_lte > loss_pct / underlying_breach / short_delta_gte >
// trailing_stop / breakeven > profit_pct. Within the same priority, market orders beat limit orders,
// tighter deadlines (smaller value for time_before_close/dte_lte) beat looser ones, and earlier
// declared rules break remaining ties.
func EvaluateExitRules(rules []ExitRuleSpec, state ExitState) ExitDecision {
	plFrac, hasPL := state.ProfitFraction()
	peak := state.PeakProfitFrac
	if hasPL && plFrac > peak {
		peak = plFrac
	}

	type candidate struct {
		dec        ExitDecision
		priority   int
		isMarket   bool
		value      float64
		onlyWithin float64
	}

	var best *candidate
	consider := func(rule ExitRuleSpec, dec ExitDecision) {
		if rule.Trigger.OnlyWithinMinOfClose > 0 {
			dec.Detail = fmt.Sprintf("%s (within %.0fm of close)", dec.Detail, rule.Trigger.OnlyWithinMinOfClose)
		}
		cand := candidate{
			dec:        dec,
			priority:   exitRulePriority(rule.Trigger.Type),
			isMarket:   rule.OrderType == "market",
			value:      rule.Trigger.Value,
			onlyWithin: rule.Trigger.OnlyWithinMinOfClose,
		}
		if best == nil {
			best = &cand
			return
		}
		if cand.priority != best.priority {
			if cand.priority > best.priority {
				best = &cand
			}
			return
		}
		if cand.isMarket != best.isMarket {
			if cand.isMarket {
				best = &cand
			}
			return
		}
		if cand.dec.TriggerType == best.dec.TriggerType {
			if (cand.dec.TriggerType == "time_before_close" || cand.dec.TriggerType == "dte_lte") &&
				cand.value < best.value-1e-9 {
				best = &cand
				return
			}
			if cand.onlyWithin > 0 && best.onlyWithin > 0 && cand.onlyWithin < best.onlyWithin-1e-9 {
				best = &cand
				return
			}
		}
	}

	for _, rule := range rules {
		t := rule.Trigger
		if t.OnlyWithinMinOfClose > 0 {
			if !state.HasTimeToClose || state.MinutesToClose > t.OnlyWithinMinOfClose+1e-9 {
				continue
			}
		}
		switch t.Type {
		case "profit_pct":
			// Market take-profit orders execute at natural bid/ask, so evaluate against
			// CloseNaturalCost when available to prevent wide spreads or zero-bid quotes
			// from triggering a losing market fill.
			tpFrac, tpHasPL := plFrac, hasPL
			if rule.OrderType == "market" {
				if natFrac, ok := state.NaturalProfitFraction(); ok {
					tpFrac, tpHasPL = natFrac, true
				}
			}
			if tpHasPL && tpFrac >= t.Value-1e-9 {
				consider(rule, ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_tp",
					Detail:      fmt.Sprintf("profit %.1f%% >= target %.1f%%", tpFrac*100, t.Value*100),
				})
			}

		case "loss_pct":
			if hasPL && plFrac <= -t.Value+1e-9 {
				consider(rule, ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_sl",
					Detail:      fmt.Sprintf("loss %.1f%% <= -%.1f%%", plFrac*100, t.Value*100),
				})
			}

		case "trailing_stop":
			armed := (t.ArmAt > 0 && peak >= t.ArmAt-1e-9) || (t.ArmAt <= 0 && peak > 1e-9)
			if hasPL && armed && (peak-plFrac) >= t.Value-1e-9 {
				consider(rule, ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_trailing",
					Detail:      fmt.Sprintf("profit %.1f%% pulled back %.1f%% from peak %.1f%%", plFrac*100, (peak-plFrac)*100, peak*100),
				})
			}

		case "breakeven":
			if hasPL && peak >= t.ArmAt-1e-9 && plFrac <= t.Value+1e-9 {
				consider(rule, ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_breakeven",
					Detail:      fmt.Sprintf("profit %.1f%% hit breakeven floor %.1f%% after peak %.1f%%", plFrac*100, t.Value*100, peak*100),
				})
			}

		case "underlying_breach":
			if state.UnderlyingSpot > 0 {
				matched := false
				for _, k := range state.ShortPutStrikes {
					if state.UnderlyingSpot <= k+t.Buffer+1e-9 {
						consider(rule, ExitDecision{
							Triggered:   true,
							RuleName:    rule.Name,
							TriggerType: t.Type,
							OrderType:   rule.OrderType,
							CloseReason: "auto_breach",
							Detail:      fmt.Sprintf("spot %.2f <= short put %.2f + %.2f", state.UnderlyingSpot, k, t.Buffer),
						})
						matched = true
						break
					}
				}
				if !matched {
					for _, k := range state.ShortCallStrikes {
						if state.UnderlyingSpot >= k-t.Buffer-1e-9 {
							consider(rule, ExitDecision{
								Triggered:   true,
								RuleName:    rule.Name,
								TriggerType: t.Type,
								OrderType:   rule.OrderType,
								CloseReason: "auto_breach",
								Detail:      fmt.Sprintf("spot %.2f >= short call %.2f - %.2f", state.UnderlyingSpot, k, t.Buffer),
							})
							break
						}
					}
				}
			}

		case "short_delta_gte":
			if state.MaxShortAbsDelta >= t.Value-1e-9 {
				consider(rule, ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_delta",
					Detail:      fmt.Sprintf("short |delta| %.3f >= %.3f", state.MaxShortAbsDelta, t.Value),
				})
			}

		case "dte_lte":
			if float64(state.RemainingDTE) <= t.Value+1e-9 {
				consider(rule, ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_dte",
					Detail:      fmt.Sprintf("DTE %d <= %.0f", state.RemainingDTE, t.Value),
				})
			}

		case "time_before_close":
			if state.HasTimeToClose && state.MinutesToClose <= t.Value+1e-9 {
				consider(rule, ExitDecision{
					Triggered:   true,
					RuleName:    rule.Name,
					TriggerType: t.Type,
					OrderType:   rule.OrderType,
					CloseReason: "auto_time",
					Detail:      fmt.Sprintf("%.1fm to close <= %.0fm", state.MinutesToClose, t.Value),
				})
			}
		}
	}

	if best != nil {
		return best.dec
	}
	return ExitDecision{}
}
