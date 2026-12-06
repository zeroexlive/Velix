package assets

import (
	"errors"
	"math/big"
	"strings"
	"testing"
)

func TestRegistryDisabledNoBTC(t *testing.T) {
	if _, ok := Lookup("BTC"); ok {
		t.Fatal("BTC must not be implied")
	}
	for _, id := range []string{"ETH", "BNB", "TRX", "SOL", "TON", "USDT"} {
		if _, ok := Lookup(id); !ok {
			t.Errorf("missing %s", id)
		}
	}
	for _, v := range Variants() {
		if v.Status != StatusDisabled {
			t.Errorf("variant %s must start disabled", v.ID())
		}
		if v.Kind == "token" {
			if err := EnableCheck(v); !errors.Is(err, ErrEnableRefused) {
				t.Errorf("unverified token %s enable must be refused, got %v", v.ID(), err)
			}
		}
	}
	bsc, ok := LookupVariant("bsc", "USDT")
	if !ok || bsc.Decimals != 18 || !strings.Contains(bsc.Disclosure, "Binance-Peg") {
		t.Fatalf("BSC USDT disclosure/decimals: %+v", bsc)
	}
}

func TestParseFormatExact(t *testing.T) {
	cases := []struct {
		in        string
		dec       int
		atomic    string
		formatted string
	}{
		{"1", 6, "1000000", "1"},
		{"1.5", 6, "1500000", "1.5"},
		{"0.000001", 6, "1", "0.000001"},
		{"1.5000000", 6, "1500000", "1.5"}, // trailing zeros exact
		{"0", 18, "0", "0"},
		{"123.456", 9, "123456000000", "123.456"},
	}
	for _, c := range cases {
		v, err := ParseDecimal(c.in, c.dec)
		if err != nil || v.String() != c.atomic {
			t.Errorf("ParseDecimal(%q,%d)=%v,%v want %s", c.in, c.dec, v, err, c.atomic)
		}
		if got := FormatDecimal(v, c.dec); got != c.formatted {
			t.Errorf("FormatDecimal(%s,%d)=%q want %q", c.atomic, c.dec, got, c.formatted)
		}
	}
	for _, bad := range []string{"", "-1", "+1", "1e3", "1.", ".5", "a", "1,000", "  "} {
		if _, err := ParseDecimal(bad, 6); err == nil {
			t.Errorf("ParseDecimal(%q) must fail", bad)
		}
	}
	if _, err := ParseDecimal("0.0000001", 6); !errors.Is(err, ErrNotRepresentable) {
		t.Errorf("excess precision must reject, got %v", err)
	}
	if _, err := ParseDecimal(strings.Repeat("9", 79), 0); err == nil {
		t.Error("NUMERIC(78,0) bound must reject")
	}
}

func TestConvertLosslessOnly(t *testing.T) {
	// 1 USDT at 6 decimals -> canonical 18.
	eth, _ := LookupVariant("ethereum", "USDT")
	v, err := NetworkToCanonical(eth, big.NewInt(1_000_000))
	if err != nil || v.String() != "1000000000000000000" {
		t.Fatalf("network->canonical %v %v", v, err)
	}
	back, err := CanonicalToNetwork(eth, v)
	if err != nil || back.String() != "1000000" {
		t.Fatalf("canonical->network %v %v", back, err)
	}
	// 1 canonical atomic unit is not representable at 6 decimals.
	if _, err := CanonicalToNetwork(eth, big.NewInt(1)); !errors.Is(err, ErrNotRepresentable) {
		t.Fatalf("dust conversion must reject, got %v", err)
	}
	// BSC 18 -> canonical 18 identity.
	bsc, _ := LookupVariant("bsc", "USDT")
	v2, err := NetworkToCanonical(bsc, big.NewInt(12345))
	if err != nil || v2.String() != "12345" {
		t.Fatalf("bsc identity %v %v", v2, err)
	}
}
