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
				Symbol:                "XSP",
				IsIndex:               true,
				CashSettled:           true,
				European:              true,
				SettlementStyle:       "PM",
				StrikeStep:            1.0,
				SettlementCloseSeries: "SP500",
				SettlementCloseScale:  0.1,
			},
			wantIndex: true,
			wantCash:  true,
		},
		{
			input:  "  xsp \t",
			wantOK: true,
			wantMeta: InstrumentMeta{
				Symbol:                "XSP",
				IsIndex:               true,
				CashSettled:           true,
				European:              true,
				SettlementStyle:       "PM",
				StrikeStep:            1.0,
				SettlementCloseSeries: "SP500",
				SettlementCloseScale:  0.1,
			},
			wantIndex: true,
			wantCash:  true,
		},
		{
			input:  "SPX",
			wantOK: true,
			wantMeta: InstrumentMeta{
				Symbol:           "SPX",
				IsIndex:          true,
				CashSettled:      true,
				European:         true,
				SettlementStyle:  "AM",
				StrikeStep:       5.0,
				OptionUnderlying: "SPX",
				OptionRoot:       "SPX",
			},
			wantIndex: true,
			wantCash:  true,
		},
		{
			input:  "spxw",
			wantOK: true,
			wantMeta: InstrumentMeta{
				Symbol:                "SPXW",
				IsIndex:               true,
				CashSettled:           true,
				European:              true,
				SettlementStyle:       "PM",
				StrikeStep:            5.0,
				SettlementCloseSeries: "SP500",
				SettlementCloseScale:  1.0,
				OptionUnderlying:      "SPX",
				OptionRoot:            "SPXW",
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

func TestSettlementCloseMapping(t *testing.T) {
	tests := []struct {
		sym        string
		wantSeries string
		wantScale  float64
		wantOK     bool
	}{
		{"XSP", "SP500", 0.1, true},
		{"  xsp ", "SP500", 0.1, true},
		{"SPXW", "SP500", 1.0, true},
		{"spxw", "SP500", 1.0, true},
		{"SPX", "", 0, false},
		{"SPY", "", 0, false},
		{"", "", 0, false},
	}
	for _, tc := range tests {
		ser, scale, ok := SettlementCloseMapping(tc.sym)
		if ser != tc.wantSeries || scale != tc.wantScale || ok != tc.wantOK {
			t.Errorf("SettlementCloseMapping(%q) = (%q, %v, %v), want (%q, %v, %v)",
				tc.sym, ser, scale, ok, tc.wantSeries, tc.wantScale, tc.wantOK)
		}
	}

	known := KnownIndexCloseSeries()
	if len(known) != 1 || known[0] != "SP500" {
		t.Fatalf("KnownIndexCloseSeries() = %v, want [SP500]", known)
	}
	syms := PMIndexSymbolsForSeries("sp500")
	if len(syms) != 2 || syms[0] != "SPXW" || syms[1] != "XSP" {
		t.Fatalf("PMIndexSymbolsForSeries(sp500) = %v, want [SPXW XSP]", syms)
	}
}

func TestOptionQueryTarget(t *testing.T) {
	tests := []struct {
		sym      string
		wantUnd  string
		wantRoot string
	}{
		{"SPXW", "SPX", "SPXW"},
		{"  spxw ", "SPX", "SPXW"},
		{"SPX", "SPX", "SPX"},
		{"XSP", "XSP", ""},
		{"SPY", "SPY", ""},
		{"", "", ""},
	}
	for _, tc := range tests {
		und, root := OptionQueryTarget(tc.sym)
		if und != tc.wantUnd || root != tc.wantRoot {
			t.Errorf("OptionQueryTarget(%q) = (%q, %q), want (%q, %q)", tc.sym, und, root, tc.wantUnd, tc.wantRoot)
		}
	}
}
