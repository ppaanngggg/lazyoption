package marketdata

import (
	"math"
	"testing"
	"time"
)

func TestSynthesizeIndexBarsFromOptionQuotes_CausalAndTop2ATM(t *testing.T) {
	loc := NYLocation()
	// 2026-11-19 is a regular Thursday trading day.
	t0930 := time.Date(2026, 11, 19, 9, 30, 5, 0, loc).UnixNano()
	t0931 := time.Date(2026, 11, 19, 9, 31, 5, 0, loc).UnixNano()

	// At 09:30, true spot ≈ 600.40:
	// K=600: C_mid=1.40, P_mid=1.00 -> S ≈ 600.40 (|C-P|=0.40)
	// K=601: C_mid=0.90, P_mid=1.50 -> S ≈ 600.40 (|C-P|=0.60)
	// K=590: far OTM noisy quote -> S = 595.00 (|C-P|=5.00, must be excluded by top-2 ATM filter!)
	// K=602: one-sided invalid quote (Bid=0) -> must be ignored.
	// At 09:31, spot moves to 601.20 (must NOT leak into 09:30!).
	quotes := []OptionQuote{
		{TsRecvNs: t0930, RawSymbol: "XSP261119C00600000", OptionType: "call", Strike: 600, Bid: 1.35, Ask: 1.45},
		{TsRecvNs: t0930, RawSymbol: "XSP261119P00600000", OptionType: "put", Strike: 600, Bid: 0.95, Ask: 1.05},
		{TsRecvNs: t0930, RawSymbol: "XSP261119C00601000", OptionType: "call", Strike: 601, Bid: 0.85, Ask: 0.95},
		{TsRecvNs: t0930, RawSymbol: "XSP261119P00601000", OptionType: "put", Strike: 601, Bid: 1.45, Ask: 1.55},
		{TsRecvNs: t0930, RawSymbol: "XSP261119C00590000", OptionType: "call", Strike: 590, Bid: 6.00, Ask: 6.20},
		{TsRecvNs: t0930, RawSymbol: "XSP261119P00590000", OptionType: "put", Strike: 590, Bid: 1.00, Ask: 1.20},
		{TsRecvNs: t0930, RawSymbol: "XSP261119C00602000", OptionType: "call", Strike: 602, Bid: 0, Ask: 0.50},
		{TsRecvNs: t0931, RawSymbol: "XSP261119C00600000", OptionType: "call", Strike: 600, Bid: 2.15, Ask: 2.25},
		{TsRecvNs: t0931, RawSymbol: "XSP261119P00600000", OptionType: "put", Strike: 600, Bid: 0.95, Ask: 1.05},
		{TsRecvNs: t0931, RawSymbol: "XSP261119C00601000", OptionType: "call", Strike: 601, Bid: 1.15, Ask: 1.25},
		{TsRecvNs: t0931, RawSymbol: "XSP261119P00601000", OptionType: "put", Strike: 601, Bid: 0.95, Ask: 1.05},
	}

	bars := SynthesizeIndexBarsFromOptionQuotes("2026-11-19", "2026-11-19", quotes, 0.045)
	if len(bars) != 390 {
		t.Fatalf("expected 390 regular-session 1m bars, got %d", len(bars))
	}
	if math.Abs(bars[0].Close-600.40) > 0.01 {
		t.Fatalf("09:30 bar close = %.4f, want ~600.40 (must be causal & ignore far-OTM 590)", bars[0].Close)
	}
	if math.Abs(bars[1].Close-601.20) > 0.01 {
		t.Fatalf("09:31 bar close = %.4f, want ~601.20", bars[1].Close)
	}
	if bars[0].Volume != 0 {
		t.Fatalf("expected index bar volume 0, got %d", bars[0].Volume)
	}
}

func TestSynthesizeIndexBarsFromOptionQuotes_HolidayReturnsNil(t *testing.T) {
	loc := NYLocation()
	// 2026-11-26 is Thanksgiving (US market holiday).
	ts := time.Date(2026, 11, 26, 10, 0, 0, 0, loc).UnixNano()
	quotes := []OptionQuote{
		{TsRecvNs: ts, RawSymbol: "XSP261126C00600000", OptionType: "call", Strike: 600, Bid: 1.0, Ask: 1.1},
		{TsRecvNs: ts, RawSymbol: "XSP261126P00600000", OptionType: "put", Strike: 600, Bid: 1.0, Ask: 1.1},
	}
	if bars := SynthesizeIndexBarsFromOptionQuotes("2026-11-26", "2026-11-26", quotes, 0.045); len(bars) != 0 {
		t.Fatalf("expected 0 bars on holiday, got %d", len(bars))
	}
}
