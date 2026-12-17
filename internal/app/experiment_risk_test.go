package app

import (
	"testing"

	"lazyoption/internal/store"
)

func TestAssessAssignmentRiskWithSpot_CashSettledIndexReturnsNil(t *testing.T) {
	spreadLegs := []store.SignalLegRecord{
		{Action: "sell", OptionType: "put", Strike: 695, Quantity: 1},
		{Action: "buy", OptionType: "put", Strike: 690, Quantity: 1},
	}
	events := []store.LedgerEventRecord{
		{EventType: "spread_settle", UnderlyingPrice: 692.50},
	}

	// XSP settled between short ($695P) and long ($690P) strikes has zero physical assignment or pin risk.
	xspTG := store.TradeGroupRecord{
		Symbol: "XSP",
		Status: "expired",
		Legs:   spreadLegs,
	}
	if got := assessAssignmentRiskWithSpot(xspTG, nil, events, 692.50); got != nil {
		t.Fatalf("assessAssignmentRiskWithSpot(XSP) = %+v, want nil", got)
	}

	// Lowercase/trimmed index symbol also returns nil.
	xspLower := xspTG
	xspLower.Symbol = " xsp "
	if got := assessAssignmentRiskWithSpot(xspLower, nil, events, 692.50); got != nil {
		t.Fatalf("assessAssignmentRiskWithSpot( xsp ) = %+v, want nil", got)
	}

	// Control: SPY with the exact same legs and settlement spot still flags pin_risk.
	spyTG := store.TradeGroupRecord{
		Symbol: "SPY",
		Status: "expired",
		Legs:   spreadLegs,
	}
	gotSPY := assessAssignmentRiskWithSpot(spyTG, nil, events, 692.50)
	if gotSPY == nil || gotSPY.Level != "pin_risk" {
		t.Fatalf("assessAssignmentRiskWithSpot(SPY) = %+v, want level=pin_risk", gotSPY)
	}
}
