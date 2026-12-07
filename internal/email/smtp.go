package email

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTPConfig comes only from environment (see internal/config). The
// password is never logged or returned by any API.
type SMTPConfig struct {
	Host     string
	Port     int
	TLSMode  string // "starttls" | "tls" (implicit) | "none" (localhost sandbox only)
	Username string
	Password string
	// AllowInsecureTLS is test-only (fake SMTP with a self-signed cert);
	// config loading never sets it.
	AllowInsecureTLS bool
	Timeout          time.Duration
}

type SMTPSender struct{ cfg SMTPConfig }

func NewSMTPSender(cfg SMTPConfig) *SMTPSender {
	if cfg.Timeout == 0 {
		cfg.Timeout = 15 * time.Second
	}
	return &SMTPSender{cfg: cfg}
}

func (s *SMTPSender) Send(ctx context.Context, from, to, subject, textBody, htmlBody string) error {
	addr := net.JoinHostPort(s.cfg.Host, fmt.Sprint(s.cfg.Port))
	dialer := net.Dialer{Timeout: s.cfg.Timeout}
	var conn net.Conn
	var err error
	tlsCfg := &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12,
		InsecureSkipVerify: s.cfg.AllowInsecureTLS} //nolint:gosec // test-only flag, never from env
	if s.cfg.TLSMode == "tls" {
		conn, err = tls.DialWithDialer(&dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(s.cfg.Timeout))
	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if s.cfg.TLSMode == "starttls" {
		if err := client.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if s.cfg.Username != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(buildMIME(from, to, subject, textBody, htmlBody))); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func buildMIME(from, to, subject, textBody, htmlBody string) string {
	var bnd [12]byte
	_, _ = rand.Read(bnd[:])
	boundary := "velix_" + hex.EncodeToString(bnd[:])
	var mid [12]byte
	_, _ = rand.Read(mid[:])
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + encodeHeader(subject) + "\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: <" + hex.EncodeToString(mid[:]) + "@velix.local>\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")
	b.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	b.WriteString(base64Wrap(textBody) + "\r\n")
	b.WriteString("--" + boundary + "\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	b.WriteString(base64Wrap(htmlBody) + "\r\n")
	b.WriteString("--" + boundary + "--\r\n")
	return b.String()
}

func encodeHeader(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
		}
	}
	// Strip CR/LF to prevent header injection.
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

func base64Wrap(s string) string {
	enc := base64.StdEncoding.EncodeToString([]byte(s))
	var out []string
	for len(enc) > 76 {
		out = append(out, enc[:76])
		enc = enc[76:]
	}
	out = append(out, enc)
	return strings.Join(out, "\r\n")
}
