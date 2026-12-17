package app

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"lazyoption/internal/domain"
	"lazyoption/internal/store"
)

// AssignmentRiskInfo captures expiration assignment / pin-risk exposure for a trade group
// held to expiration or assigned.
type AssignmentRiskInfo struct {
	Level           string  `json:"level"`                       // "assigned", "pin_risk", "full_itm", "near_pin"
	SettlementSpot  float64 `json:"settlement_spot,omitempty"`   // Underlying spot at expiration settlement
	BreachedStrike  float64 `json:"breached_strike,omitempty"`   // Breached or nearest short strike
	DistanceToShort float64 `json:"distance_to_short,omitempty"` // Distance in USD from spot to nearest short strike
	Summary         string  `json:"summary,omitempty"`           // Human-readable explanation
}

const nearPinThresholdUSD = 1.0

// assessAssignmentRisk evaluates expiration assignment / pin-risk exposure for a settled trade group.
// Returns nil when the position was closed intraday or expired safely OTM beyond nearPinThresholdUSD.
func assessAssignmentRisk(
	tg store.TradeGroupRecord,
	entryOrder *store.TradeOrderRecord,
	ledgerEvents []store.LedgerEventRecord,
) *AssignmentRiskInfo {
	return assessAssignmentRiskWithSpot(tg, entryOrder, ledgerEvents, 0)
}

func assessAssignmentRiskWithSpot(
	tg store.TradeGroupRecord,
	entryOrder *store.TradeOrderRecord,
	ledgerEvents []store.LedgerEventRecord,
	fallbackSpot float64,
) *AssignmentRiskInfo {
	if domain.IsCashSettledIndex(tg.Symbol) {
		return nil
	}
	status := strings.ToLower(strings.TrimSpace(tg.Status))
	if status != "expired" && status != "assigned" {
		return nil
	}

	var spot float64
	var assignedPut, assignedCall bool
	for _, ev := range ledgerEvents {
		et := strings.ToLower(strings.TrimSpace(ev.EventType))
		switch et {
		case "spread_settle", "expire_otm", "expire_long", "assign_put", "assign_call":
			if spot == 0 && ev.UnderlyingPrice > 0 {
				spot = ev.UnderlyingPrice
			}
			if et == "assign_put" {
				assignedPut = true
			} else if et == "assign_call" {
				assignedCall = true
			}
		}
	}
	if spot == 0 && fallbackSpot > 0 {
		spot = fallbackSpot
	}

	legs := tg.Legs
	if len(legs) == 0 && entryOrder != nil {
		legs = entryOrder.Legs
	}

	var (
		hasShortPut, hasLongPut   bool
		hasShortCall, hasLongCall bool
		shortPut, longPut         float64
		shortCall, longCall       float64
	)
	for _, leg := range legs {
		ot := strings.ToLower(strings.TrimSpace(leg.OptionType))
		act := strings.ToLower(strings.TrimSpace(leg.Action))
		isSell := strings.HasPrefix(act, "sell")
		switch ot {
		case "put":
			if isSell {
				if !hasShortPut || leg.Strike > shortPut {
					shortPut = leg.Strike
					hasShortPut = true
				}
			} else {
				if !hasLongPut || leg.Strike < longPut {
					longPut = leg.Strike
					hasLongPut = true
				}
			}
		case "call":
			if isSell {
				if !hasShortCall || leg.Strike < shortCall {
					shortCall = leg.Strike
					hasShortCall = true
				}
			} else {
				if !hasLongCall || leg.Strike > longCall {
					longCall = leg.Strike
					hasLongCall = true
				}
			}
		}
	}

	if status == "assigned" {
		var breached float64
		var side string
		switch {
		case assignedCall && !assignedPut && hasShortCall:
			breached = shortCall
			side = "C"
		case assignedPut && !assignedCall && hasShortPut:
			breached = shortPut
			side = "P"
		case hasShortCall && (!hasShortPut || (spot > 0 && spot > shortCall && !(spot < shortPut))):
			breached = shortCall
			side = "C"
		case hasShortPut:
			breached = shortPut
			side = "P"
		case hasShortCall:
			breached = shortCall
			side = "C"
		}
		dist := 0.0
		if spot > 0 && breached > 0 {
			dist = math.Round(math.Abs(spot-breached)*100) / 100
		}
		summary := fmt.Sprintf("Short $%.2f%s assigned at $%.2f spot (100 shares/contract)", breached, side, spot)
		if spot <= 0 || breached <= 0 {
			summary = "Short option assigned at expiration"
		}
		return &AssignmentRiskInfo{
			Level:           "assigned",
			SettlementSpot:  spot,
			BreachedStrike:  breached,
			DistanceToShort: dist,
			Summary:         summary,
		}
	}

	if spot <= 0 {
		return nil
	}

	// 1. Pin Risk: short leg ITM while protective long wing is OTM (or naked short ITM).
	if hasShortPut && spot < shortPut && (!hasLongPut || spot >= longPut) {
		dist := math.Round((shortPut-spot)*100) / 100
		summary := fmt.Sprintf("Pin Risk: spot $%.2f settled between short $%.0fP and long $%.0fP (short ITM by $%.2f, long OTM — ETF assignment exposure)", spot, shortPut, longPut, dist)
		if !hasLongPut {
			summary = fmt.Sprintf("Pin Risk: spot $%.2f settled below short $%.0fP by $%.2f (assignment exposure)", spot, shortPut, dist)
		}
		return &AssignmentRiskInfo{
			Level:           "pin_risk",
			SettlementSpot:  spot,
			BreachedStrike:  shortPut,
			DistanceToShort: dist,
			Summary:         summary,
		}
	}
	if hasShortCall && spot > shortCall && (!hasLongCall || spot <= longCall) {
		dist := math.Round((spot-shortCall)*100) / 100
		summary := fmt.Sprintf("Pin Risk: spot $%.2f settled between short $%.0fC and long $%.0fC (short ITM by $%.2f, long OTM — ETF assignment exposure)", spot, shortCall, longCall, dist)
		if !hasLongCall {
			summary = fmt.Sprintf("Pin Risk: spot $%.2f settled above short $%.0fC by $%.2f (assignment exposure)", spot, shortCall, dist)
		}
		return &AssignmentRiskInfo{
			Level:           "pin_risk",
			SettlementSpot:  spot,
			BreachedStrike:  shortCall,
			DistanceToShort: dist,
			Summary:         summary,
		}
	}

	// 2. Full ITM: both short and long legs ITM (auto-offsetting exercise/assignment).
	if hasShortPut && hasLongPut && spot < shortPut && spot < longPut {
		dist := math.Round((shortPut-spot)*100) / 100
		return &AssignmentRiskInfo{
			Level:           "full_itm",
			SettlementSpot:  spot,
			BreachedStrike:  shortPut,
			DistanceToShort: dist,
			Summary:         fmt.Sprintf("Full ITM: spot $%.2f breached both short $%.0fP and long $%.0fP (offsetting exercise/assignment)", spot, shortPut, longPut),
		}
	}
	if hasShortCall && hasLongCall && spot > shortCall && spot > longCall {
		dist := math.Round((spot-shortCall)*100) / 100
		return &AssignmentRiskInfo{
			Level:           "full_itm",
			SettlementSpot:  spot,
			BreachedStrike:  shortCall,
			DistanceToShort: dist,
			Summary:         fmt.Sprintf("Full ITM: spot $%.2f breached both short $%.0fC and long $%.0fC (offsetting exercise/assignment)", spot, shortCall, longCall),
		}
	}

	// 3. Near Pin: expired OTM at 16:00 ET, but within $1.00 of nearest short strike (after-hours exercise window).
	nearestDist := math.MaxFloat64
	nearestStrike := 0.0
	nearestSide := ""
	if hasShortPut {
		if d := spot - shortPut; d >= 0 && d < nearestDist {
			nearestDist = d
			nearestStrike = shortPut
			nearestSide = "P"
		}
	}
	if hasShortCall {
		if d := shortCall - spot; d >= 0 && d < nearestDist {
			nearestDist = d
			nearestStrike = shortCall
			nearestSide = "C"
		}
	}
	if nearestDist <= nearPinThresholdUSD {
		dist := math.Round(nearestDist*100) / 100
		return &AssignmentRiskInfo{
			Level:           "near_pin",
			SettlementSpot:  spot,
			BreachedStrike:  nearestStrike,
			DistanceToShort: dist,
			Summary:         fmt.Sprintf("Near Pin: spot $%.2f closed only $%.2f from short $%.0f%s (after-hours 16:00–17:30 ET exercise risk)", spot, dist, nearestStrike, nearestSide),
		}
	}

	return nil
}

type equityRiskMetrics struct {
	sharpeRatio         float64
	sortinoRatio        float64
	calmarRatio         float64
	longestDrawdownDays int
	worstDayPL          float64
	cvar95              float64
}

func computeEquityRiskMetrics(
	points []store.EquityPointRecord,
	initialEquity float64,
	annualizedReturnPct float64,
	maxDrawdownPct float64,
) equityRiskMetrics {
	var out equityRiskMetrics
	if maxDrawdownPct > 1e-9 {
		out.calmarRatio = math.Round((annualizedReturnPct/maxDrawdownPct)*100) / 100
	}
	if len(points) == 0 {
		return out
	}

	// Longest underwater drawdown duration in trading days.
	peak := initialEquity
	if peak <= 0 {
		peak = points[0].TotalEquity
	}
	curDD := 0
	for _, pt := range points {
		if pt.TotalEquity >= peak-1e-9 {
			peak = pt.TotalEquity
			curDD = 0
		} else {
			curDD++
			if curDD > out.longestDrawdownDays {
				out.longestDrawdownDays = curDD
			}
		}
	}

	// Daily simple returns (rf = 0, standard for unfunded/margin option overlay backtests
	// where idle cash earns 0% in simulation) and daily USD P&L.
	startIdx := 0
	prevEq := initialEquity
	if prevEq <= 0 {
		prevEq = points[0].TotalEquity
		startIdx = 1
	}
	dailyReturns := make([]float64, 0, len(points))
	dailyPLs := make([]float64, 0, len(points))
	for i := startIdx; i < len(points); i++ {
		eq := points[i].TotalEquity
		if prevEq > 1e-9 {
			dPL := eq - prevEq
			dailyPLs = append(dailyPLs, dPL)
			dailyReturns = append(dailyReturns, dPL/prevEq)
		}
		prevEq = eq
	}

	if n := len(dailyReturns); n >= 2 {
		sum := 0.0
		for _, x := range dailyReturns {
			sum += x
		}
		mean := sum / float64(n)

		varSq := 0.0
		downsideSq := 0.0
		for _, x := range dailyReturns {
			diff := x - mean
			varSq += diff * diff
			if x < 0 {
				downsideSq += x * x
			}
		}
		std := math.Sqrt(varSq / float64(n-1))
		if std > 1e-12 {
			out.sharpeRatio = math.Round(((mean/std)*math.Sqrt(252.0))*100) / 100
		}
		downsideDev := math.Sqrt(downsideSq / float64(n))
		if downsideDev > 1e-12 {
			out.sortinoRatio = math.Round(((mean/downsideDev)*math.Sqrt(252.0))*100) / 100
		}
	}

	if n := len(dailyPLs); n > 0 {
		sort.Float64s(dailyPLs)
		out.worstDayPL = math.Round(dailyPLs[0]*100) / 100
		tailCount := int(math.Ceil(0.05 * float64(n)))
		if tailCount < 1 {
			tailCount = 1
		}
		if tailCount > n {
			tailCount = n
		}
		tailSum := 0.0
		for i := 0; i < tailCount; i++ {
			tailSum += dailyPLs[i]
		}
		out.cvar95 = math.Round((tailSum/float64(tailCount))*100) / 100
	}

	return out
}

type marginNormalizedMetrics struct {
	requiredCapital float64
	romcPct         float64
	annRoMCPct      float64
	rorcPct         float64
	maxDDMarginPct  float64
	romad           float64
}

func inferExperimentSizingMode(strategies []store.StrategyRecord) string {
	if len(strategies) == 0 {
		return "fixed"
	}
	hasFixed := false
	hasRiskPct := false
	for _, st := range strategies {
		if strings.EqualFold(strings.TrimSpace(st.Spec.Sizing.Mode), "risk_pct") {
			hasRiskPct = true
		} else {
			hasFixed = true
		}
	}
	if hasFixed && hasRiskPct {
		return "mixed"
	}
	if hasRiskPct {
		return "risk_pct"
	}
	return "fixed"
}

func computeTradeGroupRiskUSD(tg store.TradeGroupRecord, openOrder *store.TradeOrderRecord) float64 {
	if openOrder != nil {
		if openOrder.Collateral > 1e-9 {
			return openOrder.Collateral
		}
		if openOrder.MaxLoss > 1e-9 {
			return openOrder.MaxLoss
		}
	}
	if tg.Collateral > 1e-9 {
		return tg.Collateral
	}
	qty := tg.OpenQuantity
	if qty < 1 {
		qty = 1
	}
	return math.Abs(tg.EntryCredit) * float64(qty) * 100.0
}

func computeMaxDrawdownUSDFromPoints(points []store.EquityPointRecord, initialEquity float64) float64 {
	if len(points) == 0 {
		return 0
	}
	peak := initialEquity
	if peak <= 0 {
		peak = points[0].TotalEquity
	}
	maxDD := 0.0
	for _, pt := range points {
		if pt.TotalEquity > peak {
			peak = pt.TotalEquity
		}
		if dd := peak - pt.TotalEquity; dd > maxDD {
			maxDD = dd
		}
	}
	return math.Round(maxDD*100) / 100
}

func computeMarginNormalizedMetrics(netPL, peakCollateral, maxDDUSD float64, tradingDays int, calendarDays float64) marginNormalizedMetrics {
	var out marginNormalizedMetrics
	reqCap := peakCollateral + maxDDUSD
	out.requiredCapital = math.Round(reqCap*100) / 100
	if peakCollateral > 1e-9 {
		romc := (netPL / peakCollateral) * 100.0
		out.romcPct = math.Round(romc*100) / 100
		out.maxDDMarginPct = math.Round(((maxDDUSD/peakCollateral)*100.0)*100) / 100
		if tradingDays > 0 {
			out.annRoMCPct = math.Round((romc*(252.0/float64(tradingDays)))*100) / 100
		} else if calendarDays >= 1 {
			out.annRoMCPct = math.Round((romc*(365.0/calendarDays))*100) / 100
		}
	}
	if reqCap > 1e-9 {
		out.rorcPct = math.Round(((netPL/reqCap)*100.0)*100) / 100
	}
	if maxDDUSD > 1e-9 {
		out.romad = math.Round((netPL/maxDDUSD)*100) / 100
	}
	return out
}

func buildMarginDailyReturns(points []store.EquityPointRecord, initialEquity, peakCollateral float64) map[string]float64 {
	daily := make(map[string]float64, len(points))
	if len(points) == 0 || peakCollateral <= 1e-9 {
		return daily
	}
	prevEq := initialEquity
	startIdx := 0
	if prevEq <= 1e-9 {
		prevEq = points[0].TotalEquity
		startIdx = 1
	}
	for i := startIdx; i < len(points); i++ {
		eq := points[i].TotalEquity
		d := equityPointDate(points[i].Timestamp)
		if d != "" {
			daily[d] = (eq - prevEq) / peakCollateral
		}
		prevEq = eq
	}
	return daily
}

type tradeGroupScalarSummary struct {
	closedTrades         int
	wins                 int
	losses               int
	winRate              float64
	profitFactor         *float64
	profitFactorInfinite bool
	expectancy           float64
	avgRoRPct            float64
}

func computeTradeGroupScalarSummary(groups []store.TradeGroupRecord, orders []store.TradeOrderRecord) tradeGroupScalarSummary {
	orderByID := make(map[int64]store.TradeOrderRecord, len(orders))
	for _, o := range orders {
		orderByID[o.ID] = o
	}
	var (
		out          tradeGroupScalarSummary
		grossWin     float64
		grossLoss    float64
		settledPLSum float64
		rorPctSum    float64
		rorCount     int
	)
	for _, tg := range groups {
		if !isSettledTradeGroupStatus(tg.Status) {
			continue
		}
		out.closedTrades++
		settledPLSum += tg.RealizedPL
		if tg.RealizedPL > 0 {
			out.wins++
			grossWin += tg.RealizedPL
		} else if tg.RealizedPL < 0 {
			out.losses++
			grossLoss += -tg.RealizedPL
		}
		var openOrd *store.TradeOrderRecord
		if tg.OpenOrderID != nil {
			if eo, ok := orderByID[*tg.OpenOrderID]; ok {
				eoCopy := eo
				openOrd = &eoCopy
			}
		}
		if riskUSD := computeTradeGroupRiskUSD(tg, openOrd); riskUSD > 1e-9 {
			rorPctSum += (tg.RealizedPL / riskUSD) * 100.0
			rorCount++
		}
	}
	if out.closedTrades > 0 {
		out.winRate = math.Round((float64(out.wins)/float64(out.closedTrades))*10000) / 10000
		out.expectancy = math.Round((settledPLSum/float64(out.closedTrades))*100) / 100
	}
	if grossLoss > 0 {
		pf := math.Round((grossWin/grossLoss)*100) / 100
		out.profitFactor = &pf
	} else if grossWin > 0 {
		out.profitFactorInfinite = true
	}
	if rorCount > 0 {
		out.avgRoRPct = math.Round((rorPctSum/float64(rorCount))*100) / 100
	}
	return out
}

func computeRiskMetricsFromDailyReturns(
	dailyReturns []float64,
	dailyPLs []float64,
	points []store.EquityPointRecord,
	initialEquity float64,
	annualizedReturnPct float64,
	maxDrawdownPct float64,
) equityRiskMetrics {
	var out equityRiskMetrics
	if maxDrawdownPct > 1e-9 {
		out.calmarRatio = math.Round((annualizedReturnPct/maxDrawdownPct)*100) / 100
	}
	if len(points) > 0 {
		peak := initialEquity
		if peak <= 0 {
			peak = points[0].TotalEquity
		}
		curDD := 0
		for _, pt := range points {
			if pt.TotalEquity >= peak-1e-9 {
				peak = pt.TotalEquity
				curDD = 0
			} else {
				curDD++
				if curDD > out.longestDrawdownDays {
					out.longestDrawdownDays = curDD
				}
			}
		}
	}
	if n := len(dailyReturns); n >= 2 {
		sum := 0.0
		for _, x := range dailyReturns {
			sum += x
		}
		mean := sum / float64(n)
		varSq := 0.0
		downsideSq := 0.0
		for _, x := range dailyReturns {
			diff := x - mean
			varSq += diff * diff
			if x < 0 {
				downsideSq += x * x
			}
		}
		std := math.Sqrt(varSq / float64(n-1))
		if std > 1e-12 {
			out.sharpeRatio = math.Round(((mean/std)*math.Sqrt(252.0))*100) / 100
		}
		downsideDev := math.Sqrt(downsideSq / float64(n))
		if downsideDev > 1e-12 {
			out.sortinoRatio = math.Round(((mean/downsideDev)*math.Sqrt(252.0))*100) / 100
		}
	}
	if n := len(dailyPLs); n > 0 {
		sortedPLs := append([]float64(nil), dailyPLs...)
		sort.Float64s(sortedPLs)
		out.worstDayPL = math.Round(sortedPLs[0]*100) / 100
		tailCount := int(math.Ceil(0.05 * float64(n)))
		if tailCount < 1 {
			tailCount = 1
		}
		if tailCount > n {
			tailCount = n
		}
		tailSum := 0.0
		for i := 0; i < tailCount; i++ {
			tailSum += sortedPLs[i]
		}
		out.cvar95 = math.Round((tailSum/float64(tailCount))*100) / 100
	}
	return out
}
