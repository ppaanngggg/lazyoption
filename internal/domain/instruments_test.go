package domain

import "testing"

func TestLookupInstrument(t *testing.T) {
	tests := []struct {
		input     string
		wantOK    bool
		wantMeta  InstrumentMeta
		wantIndex bool
		wantCash  bool
	}{
		{
			input:  "XSP",
			wantOK: true,
			wantMeta: InstrumentMeta{
				Symbol:          "XSP",
				IsIndex:         true,
				CashSettled:     true,
				European:        true,
				SettlementStyle: "PM",
				StrikeStep:      1.0,
			},
			wantIndex: true,
			wantCash:  true,
		},
		{
			input:  "  xsp \t",
			wantOK: true,
			wantMeta: InstrumentMeta{
				Symbol:          "XSP",
				IsIndex:         true,
				CashSettled:     true,
				European:        true,
				SettlementStyle: "PM",
				StrikeStep:      1.0,
			},
			wantIndex: true,
			wantCash:  true,
		},
		{
			input:  "SPX",
			wantOK: true,
			wantMeta: InstrumentMeta{
				Symbol:          "SPX",
				IsIndex:         true,
				CashSettled:     true,
				European:        true,
				SettlementStyle: "AM",
				StrikeStep:      5.0,
			},
			wantIndex: true,
			wantCash:  true,
		},
		{
			input:  "spxw",
			wantOK: true,
			wantMeta: InstrumentMeta{
				Symbol:          "SPXW",
				IsIndex:         true,
				CashSettled:     true,
				European:        true,
				SettlementStyle: "PM",
				StrikeStep:      5.0,
			},
			wantIndex: true,
			wantCash:  true,
		},
		{
			input:     "SPY",
			wantOK:    false,
			wantIndex: false,
			wantCash:  false,
		},
		{
			input:     "",
			wantOK:    false,
			wantIndex: false,
			wantCash:  false,
		},
	}

	for _, tc := range tests {
		got, ok := LookupInstrument(tc.input)
		if ok != tc.wantOK {
			t.Errorf("LookupInstrument(%q) ok = %v, want %v", tc.input, ok, tc.wantOK)
		}
		if got != tc.wantMeta {
			t.Errorf("LookupInstrument(%q) = %+v, want %+v", tc.input, got, tc.wantMeta)
		}
		if idx := IsIndexSymbol(tc.input); idx != tc.wantIndex {
			t.Errorf("IsIndexSymbol(%q) = %v, want %v", tc.input, idx, tc.wantIndex)
		}
		if cash := IsCashSettledIndex(tc.input); cash != tc.wantCash {
			t.Errorf("IsCashSettledIndex(%q) = %v, want %v", tc.input, cash, tc.wantCash)
		}
	}
}
