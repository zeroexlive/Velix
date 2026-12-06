package custody

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SignRequest implements Custodium's actual HMAC (waas/security/hmac/
// signing.py at the pinned revision): LF-joined uppercase METHOD, exact
// path+query as the server receives it, decimal Unix seconds, nonce and
// lowercase hex SHA256(raw body), no trailing newline. Hex HMAC-SHA256
// with the literal UTF-8 secret.
func SignRequest(secret, method, pathWithQuery, timestamp, nonce string, body []byte) string {
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{
		strings.ToUpper(method), pathWithQuery, timestamp, nonce,
		hex.EncodeToString(digest[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyRequestSignature is the server-side counterpart (contract double).
func VerifyRequestSignature(secret, signature, method, pathWithQuery, timestamp, nonce string, body []byte) bool {
	expected := SignRequest(secret, method, pathWithQuery, timestamp, nonce, body)
	return hmac.Equal([]byte(expected), []byte(strings.ToLower(strings.TrimSpace(signature))))
}

// SignWebhook produces the WaaS-Signature header value:
// t=<unix>,v1=hex(HMAC-SHA256(secret, "<t>." + raw body)).
func SignWebhook(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", timestamp)
	mac.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", timestamp, hex.EncodeToString(mac.Sum(nil)))
}

// VerifyWebhook checks a WaaS-Signature header against the raw body with
// constant-time comparison and a bounded replay window. The secret is
// bound to one endpoint/environment by configuration; rotation replaces
// it immediately upstream, so only the configured secret verifies.
func VerifyWebhook(secret, header string, body []byte, now time.Time, window time.Duration) error {
	if secret == "" {
		return ErrNotConfigured
	}
	var tsStr, sig string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			return fmt.Errorf("%w: malformed WaaS-Signature", ErrValidation)
		}
		switch k {
		case "t":
			tsStr = v
		case "v1":
			sig = strings.ToLower(v)
		}
	}
	if tsStr == "" || sig == "" {
		return fmt.Errorf("%w: malformed WaaS-Signature", ErrValidation)
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: webhook timestamp", ErrValidation)
	}
	if window <= 0 {
		window = 5 * time.Minute
	}
	skew := now.Unix() - ts
	if skew < 0 {
		skew = -skew
	}
	if skew > int64(window/time.Second) {
		return fmt.Errorf("%w: webhook timestamp outside replay window", ErrValidation)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsStr + "."))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(sig)) {
		return fmt.Errorf("%w: webhook signature mismatch", ErrValidation)
	}
	return nil
}
