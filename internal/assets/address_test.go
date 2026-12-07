package assets_test

import (
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/assets"
)

func TestNormalizeAddressVectors(t *testing.T) {
	good := []struct{ network, in, want string }{
		// EIP-55 specification vectors.
		{"ethereum", "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed", "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed"},
		{"ethereum", "0xfB6916095ca1df60bB79Ce92cE3Ea74c37c5d359", "0xfB6916095ca1df60bB79Ce92cE3Ea74c37c5d359"},
		{"bsc", "0xdbF03B407c01E7cD3CBea99509d93f8DDDC8C6FB", "0xdbF03B407c01E7cD3CBea99509d93f8DDDC8C6FB"},
		// All-lower / all-upper carry no checksum; normalized to EIP-55.
		{"ethereum", "0x5aaeb6053f3e94c9b9a09f33669435e7ef1beaed", "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed"},
		{"ethereum", "0x1111111111111111111111111111111111111111", "0x1111111111111111111111111111111111111111"},
		// Tron USDT contract (base58check).
		{"tron", "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t", "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"},
		// Solana system program (32 zero bytes) + USDC mint.
		{"solana", "11111111111111111111111111111111", "11111111111111111111111111111111"},
		{"solana", "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v", "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"},
		// TON friendly bounceable/non-bounceable (CRC16 verified) + raw.
		{"ton", "EQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqB2N", "EQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqB2N"},
		{"ton", "UQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqEBI", "UQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqEBI"},
		{"ton", "0:" + strings.Repeat("AB", 32), "0:" + strings.Repeat("ab", 32)},
	}
	for _, c := range good {
		got, err := assets.NormalizeAddress(c.network, c.in)
		if err != nil || got != c.want {
			t.Errorf("%s %s: got %q err %v, want %q", c.network, c.in, got, err, c.want)
		}
	}
	bad := []struct{ network, in string }{
		{"ethereum", "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAeD"}, // checksum flip
		{"ethereum", "5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed"},   // no 0x
		{"ethereum", "0x1234"},
		{"bsc", "0xZZ11111111111111111111111111111111111111"},
		{"tron", "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6u"}, // checksum char changed
		{"tron", "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6"},  // short
		{"tron", "0x1111111111111111111111111111111111111111"},
		{"solana", "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTD"},     // 30 bytes
		{"solana", "0OIl1111111111111111111111111111"},              // non-base58 chars
		{"solana", "111111111111111111111111111111111"},             // 33 zero bytes
		{"ton", "EQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqB2M"}, // CRC mismatch
		{"ton", "EQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqB2"},  // short
		{"ton", "2:83dfd552082a1a1b84a2b2d2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2b2"},
		{"bitcoin", "bc1qar0srrr7xfkvy5l643lydnw9re59gtzzwf5mdq"}, // no BTC in scope
		{"ethereum", ""},
	}
	for _, c := range bad {
		if got, err := assets.NormalizeAddress(c.network, c.in); err == nil {
			t.Errorf("%s %q: accepted as %q, want refusal", c.network, c.in, got)
		}
	}
}

func TestValidateMemoPolicy(t *testing.T) {
	if m, err := assets.ValidateMemo("ton", "  order-123  "); err != nil || m != "order-123" {
		t.Fatalf("ton memo %q %v", m, err)
	}
	if _, err := assets.ValidateMemo("ethereum", "tag-1"); err == nil {
		t.Fatal("EVM memo must be refused, not dropped")
	}
	if _, err := assets.ValidateMemo("ton", strings.Repeat("a", 129)); err == nil {
		t.Fatal("overlong TON memo accepted")
	}
	if _, err := assets.ValidateMemo("solana", "bad\x01memo"); err == nil {
		t.Fatal("control character memo accepted")
	}
	if m, err := assets.ValidateMemo("bsc", ""); err != nil || m != "" {
		t.Fatalf("empty EVM memo %q %v", m, err)
	}
}
