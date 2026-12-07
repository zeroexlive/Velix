package assets

// Per-network destination address validation + memo/tag policy.
//
// Validators are checksum-real, not format-only:
//   - ethereum/bsc: EIP-55 mixed-case checksum enforced when present;
//     all-lower/all-upper accepted and normalized to checksummed form.
//   - tron: base58check (0x41 prefix, double-SHA256 checksum).
//   - solana: base58 decoding to exactly 32 bytes.
//   - ton: friendly form (tag/workchain/CRC16-XMODEM) or raw
//     workchain:hex form; friendly normalized by re-encoding, raw by
//     lowercasing the hash.
//
// NormalizeAddress returns the canonical stored form. Callers must store
// and compare the normalized form so equivalent spellings cannot bypass
// the address-book allowlist or cooling period.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/sha3"
)

var (
	ErrInvalidAddress = errors.New("assets: invalid destination address")
	ErrInvalidMemo    = errors.New("assets: invalid memo/tag")
)

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

func base58Decode(s string) ([]byte, error) {
	if s == "" {
		return nil, ErrInvalidAddress
	}
	// Leading '1's are leading zero bytes.
	zeros := 0
	for zeros < len(s) && s[zeros] == '1' {
		zeros++
	}
	// Big-number base conversion, bounded input length.
	if len(s) > 64 {
		return nil, ErrInvalidAddress
	}
	var acc []byte // big-endian accumulator
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(base58Alphabet, s[i])
		if idx < 0 {
			return nil, ErrInvalidAddress
		}
		carry := idx
		for j := len(acc) - 1; j >= 0; j-- {
			carry += 58 * int(acc[j])
			acc[j] = byte(carry % 256)
			carry /= 256
		}
		for carry > 0 {
			acc = append([]byte{byte(carry % 256)}, acc...)
			carry /= 256
		}
	}
	out := make([]byte, zeros, zeros+len(acc))
	return append(out, acc...), nil
}

func base58Encode(b []byte) string {
	zeros := 0
	for zeros < len(b) && b[zeros] == 0 {
		zeros++
	}
	var acc []byte // base58 digits, big-endian values
	for _, c := range b[zeros:] {
		carry := int(c)
		for j := len(acc) - 1; j >= 0; j-- {
			carry += 256 * int(acc[j])
			acc[j] = byte(carry % 58)
			carry /= 58
		}
		for carry > 0 {
			acc = append([]byte{byte(carry % 58)}, acc...)
			carry /= 58
		}
	}
	var sb strings.Builder
	sb.WriteString(strings.Repeat("1", zeros))
	for _, d := range acc {
		sb.WriteByte(base58Alphabet[d])
	}
	return sb.String()
}

// --- EVM (EIP-55) ---

func evmChecksum(lowerHex string) string {
	h := sha3.NewLegacyKeccak256()
	h.Write([]byte(lowerHex))
	sum := hex.EncodeToString(h.Sum(nil))
	out := []byte(lowerHex)
	for i := 0; i < len(out); i++ {
		if out[i] >= 'a' && out[i] <= 'f' && sum[i] >= '8' {
			out[i] = out[i] - 'a' + 'A'
		}
	}
	return "0x" + string(out)
}

func normalizeEVM(address string) (string, error) {
	if len(address) != 42 || !strings.HasPrefix(address, "0x") {
		return "", ErrInvalidAddress
	}
	hexPart := address[2:]
	raw, err := hex.DecodeString(hexPart)
	if err != nil || len(raw) != 20 {
		return "", ErrInvalidAddress
	}
	lower := strings.ToLower(hexPart)
	checksummed := evmChecksum(lower)
	// Mixed-case input claims an EIP-55 checksum: enforce it exactly.
	// All-lower / all-upper carry no checksum and are accepted.
	if hexPart != lower && hexPart != strings.ToUpper(hexPart) && address != checksummed {
		return "", fmt.Errorf("%w: EIP-55 checksum mismatch", ErrInvalidAddress)
	}
	return checksummed, nil
}

// --- Tron base58check ---

func normalizeTron(address string) (string, error) {
	raw, err := base58Decode(address)
	if err != nil || len(raw) != 25 || raw[0] != 0x41 {
		return "", ErrInvalidAddress
	}
	payload, check := raw[:21], raw[21:]
	first := sha256.Sum256(payload)
	second := sha256.Sum256(first[:])
	if string(second[:4]) != string(check) {
		return "", fmt.Errorf("%w: tron base58check checksum mismatch", ErrInvalidAddress)
	}
	return base58Encode(raw), nil
}

// --- Solana base58 32-byte ---

func normalizeSolana(address string) (string, error) {
	raw, err := base58Decode(address)
	if err != nil || len(raw) != 32 {
		return "", ErrInvalidAddress
	}
	return base58Encode(raw), nil
}

// --- TON friendly / raw ---

func crc16XMODEM(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func normalizeTON(address string) (string, error) {
	// Raw form: workchain:64-hex (workchain 0 or -1).
	if wc, hash, ok := strings.Cut(address, ":"); ok {
		if wc != "0" && wc != "-1" {
			return "", ErrInvalidAddress
		}
		raw, err := hex.DecodeString(hash)
		if err != nil || len(raw) != 32 {
			return "", ErrInvalidAddress
		}
		return wc + ":" + strings.ToLower(hash), nil
	}
	// Friendly form: 48-char base64url of tag|workchain|hash|CRC16.
	if len(address) != 48 {
		return "", ErrInvalidAddress
	}
	raw, err := base64.RawURLEncoding.DecodeString(address)
	if err != nil || len(raw) != 36 {
		return "", ErrInvalidAddress
	}
	switch raw[0] {
	case 0x11, 0x51, // bounceable / non-bounceable
		0x91, 0xD1: // testnet-flagged variants
	default:
		return "", fmt.Errorf("%w: ton address tag invalid", ErrInvalidAddress)
	}
	if raw[1] != 0x00 && raw[1] != 0xff {
		return "", fmt.Errorf("%w: ton workchain invalid", ErrInvalidAddress)
	}
	crc := crc16XMODEM(raw[:34])
	if byte(crc>>8) != raw[34] || byte(crc) != raw[35] {
		return "", fmt.Errorf("%w: ton CRC16 checksum mismatch", ErrInvalidAddress)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// NormalizeAddress validates address for network and returns its
// canonical form. Unknown networks (incl. BTC, not in scope) refuse.
func NormalizeAddress(network, address string) (string, error) {
	address = strings.TrimSpace(address)
	var (
		out string
		err error
	)
	switch network {
	case "ethereum", "bsc":
		out, err = normalizeEVM(address)
	case "tron":
		out, err = normalizeTron(address)
	case "solana":
		out, err = normalizeSolana(address)
	case "ton":
		out, err = normalizeTON(address)
	default:
		return "", fmt.Errorf("%w: unknown network %q", ErrInvalidAddress, network)
	}
	if err != nil {
		return "", fmt.Errorf("%w (%s)", err, network)
	}
	return out, nil
}

// MemoPolicy describes memo/tag support for one network. A memo on a
// network that cannot carry one is refused, never silently dropped:
// dropping a destination tag can lose funds at the receiver.
type MemoPolicy struct {
	Network   string `json:"network"`
	Supported bool   `json:"supported"`
	Required  bool   `json:"required"`
	MaxChars  int    `json:"max_chars"`
	Note      string `json:"note"`
}

func MemoPolicyFor(network string) (MemoPolicy, bool) {
	switch network {
	case "ton":
		return MemoPolicy{Network: network, Supported: true, MaxChars: 128,
			Note: "TON comment/memo; required by some receivers, confirm with destination"}, true
	case "solana":
		return MemoPolicy{Network: network, Supported: true, MaxChars: 256,
			Note: "Solana memo"}, true
	case "tron":
		return MemoPolicy{Network: network, Supported: true, MaxChars: 256,
			Note: "Tron memo"}, true
	case "ethereum", "bsc":
		return MemoPolicy{Network: network, Supported: false, MaxChars: 0,
			Note: "EVM transfers carry no memo/tag"}, true
	}
	return MemoPolicy{}, false
}

// ValidateMemo enforces the per-network memo policy and returns the
// normalized memo (trimmed). Control characters are always refused.
func ValidateMemo(network, memo string) (string, error) {
	pol, ok := MemoPolicyFor(network)
	if !ok {
		return "", fmt.Errorf("%w: unknown network %q", ErrInvalidMemo, network)
	}
	memo = strings.TrimSpace(memo)
	if memo == "" {
		if pol.Required {
			return "", fmt.Errorf("%w: memo required for %s", ErrInvalidMemo, network)
		}
		return "", nil
	}
	if !pol.Supported {
		return "", fmt.Errorf("%w: %s does not support memo/tag; refusing rather than dropping it", ErrInvalidMemo, network)
	}
	if !utf8.ValidString(memo) || utf8.RuneCountInString(memo) > pol.MaxChars {
		return "", fmt.Errorf("%w: memo exceeds %d characters for %s", ErrInvalidMemo, pol.MaxChars, network)
	}
	for _, r := range memo {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: memo contains control characters", ErrInvalidMemo)
		}
	}
	return memo, nil
}
