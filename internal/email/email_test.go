package email

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSMTP struct {
	ln       net.Listener
	mu       sync.Mutex
	messages []string
	authUser string
	authPass string
	failAuth bool
	startTLS bool
	cert     tls.Certificate
}

func newFakeSMTP(t *testing.T, startTLS bool) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln, startTLS: startTLS}
	if startTLS {
		f.cert = selfSigned(t)
	}
	go f.serve()
	t.Cleanup(func() { ln.Close() })
	return f
}

func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{SerialNumber: big.NewInt(1),
		Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:   time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	w := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
	w("220 fake ESMTP")
	tlsDone := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO") || strings.HasPrefix(cmd, "HELO"):
			if f.startTLS && !tlsDone {
				w("250-fake")
				w("250-STARTTLS")
				w("250 AUTH PLAIN")
			} else {
				w("250-fake")
				w("250 AUTH PLAIN")
			}
		case cmd == "STARTTLS":
			w("220 ready")
			tconn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{f.cert}})
			if err := tconn.Handshake(); err != nil {
				return
			}
			conn = tconn
			r = bufio.NewReader(conn)
			tlsDone = true
		case strings.HasPrefix(cmd, "AUTH PLAIN"):
			parts := strings.Fields(strings.TrimSpace(line))
			raw := ""
			if len(parts) == 3 {
				raw = parts[2]
			} else {
				w("334 ")
				rawLine, _ := r.ReadString('\n')
				raw = strings.TrimSpace(rawLine)
			}
			dec, _ := base64.StdEncoding.DecodeString(raw)
			fields := strings.Split(string(dec), "\x00")
			f.mu.Lock()
			if len(fields) == 3 {
				f.authUser, f.authPass = fields[1], fields[2]
			}
			fail := f.failAuth
			f.mu.Unlock()
			if fail {
				w("535 authentication failed")
			} else {
				w("235 ok")
			}
		case strings.HasPrefix(cmd, "MAIL FROM"):
			w("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO"):
			w("250 ok")
		case cmd == "DATA":
			w("354 go")
			var msg strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimSpace(l) == "." {
					break
				}
				msg.WriteString(l)
			}
			f.mu.Lock()
			f.messages = append(f.messages, msg.String())
			f.mu.Unlock()
			w("250 queued")
		case cmd == "QUIT":
			w("221 bye")
			return
		default:
			w("250 ok")
		}
	}
}

func testKey() []byte { return []byte("0123456789abcdef0123456789abcdef") }

func svcWith(sender Sender) (*Service, *MemoryStore) {
	store := NewMemoryStore()
	return NewService(store, sender, "no-reply@velix.example", "", testKey()), store
}

func TestUnconfiguredUnavailable(t *testing.T) {
	svc := NewService(NewMemoryStore(), nil, "", "", nil)
	if svc.Configured() || svc.State() != "unavailable" {
		t.Fatal("must be unavailable")
	}
	if _, _, err := svc.Enqueue(context.Background(), KindVerifyEmail, "a@example.com", "en", nil, "k1"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("enqueue err=%v", err)
	}
	if _, _, _, err := svc.ProcessDue(context.Background(), 10); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("process err=%v", err)
	}
}

func TestPlainSMTPDeliveryAndEncryption(t *testing.T) {
	fake := newFakeSMTP(t, false)
	sender := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: fake.port(), TLSMode: "none",
		Username: "user1", Password: "s3cret-pass"})
	svc, store := svcWith(sender)
	ctx := context.Background()
	rec, created, err := svc.Enqueue(ctx, KindVerifyEmail, "alice@example.com", "fa",
		map[string]string{"token": "tok-secret-123"}, "verify:1")
	if err != nil || !created {
		t.Fatalf("enqueue %v %v", created, err)
	}
	// Payload at rest must not contain recipient or token.
	if strings.Contains(string(rec.PayloadEnc), "alice") || strings.Contains(string(rec.PayloadEnc), "tok-secret") {
		t.Fatal("payload not encrypted")
	}
	if rec.MaskedRecipient != "a***@example.com" {
		t.Fatalf("masked=%q", rec.MaskedRecipient)
	}
	// Idempotent replay.
	_, created, err = svc.Enqueue(ctx, KindVerifyEmail, "alice@example.com", "fa",
		map[string]string{"token": "tok-secret-123"}, "verify:1")
	if err != nil || created {
		t.Fatalf("replay created=%v err=%v", created, err)
	}
	sent, _, _, err := svc.ProcessDue(ctx, 10)
	if err != nil || sent != 1 {
		t.Fatalf("process sent=%d err=%v", sent, err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.messages) != 1 || fake.authUser != "user1" || fake.authPass != "s3cret-pass" {
		t.Fatalf("messages=%d auth=%q", len(fake.messages), fake.authUser)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(
		strings.Split(fake.messages[0], "\r\n\r\n")[1]), ""))
	_ = raw
	if !strings.Contains(fake.messages[0], "multipart/alternative") {
		t.Fatal("not multipart")
	}
	h, err := svc.Health(ctx, 10)
	if err != nil || h.Counts["sent"] != 1 || len(h.Recent) != 1 {
		t.Fatalf("health %+v %v", h, err)
	}
	if strings.Contains(h.Recent[0].MaskedRecipient, "alice") {
		t.Fatal("health leaks recipient")
	}
	_ = store
}

func TestStartTLSDelivery(t *testing.T) {
	fake := newFakeSMTP(t, true)
	sender := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: fake.port(), TLSMode: "starttls",
		AllowInsecureTLS: true})
	svc, _ := svcWith(sender)
	ctx := context.Background()
	if _, _, err := svc.Enqueue(ctx, KindSecurityAlert, "bob@example.com", "ar",
		map[string]string{"detail": "password_changed"}, "sec:1"); err != nil {
		t.Fatal(err)
	}
	sent, _, _, err := svc.ProcessDue(ctx, 10)
	if err != nil || sent != 1 {
		t.Fatalf("sent=%d err=%v", sent, err)
	}
}

func TestAuthFailureRetryThenDead(t *testing.T) {
	fake := newFakeSMTP(t, false)
	fake.failAuth = true
	sender := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: fake.port(), TLSMode: "none",
		Username: "u", Password: "wrong"})
	svc, _ := svcWith(sender)
	svc.MaxAttempts = 2
	now := time.Now().UTC()
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	if _, _, err := svc.Enqueue(ctx, KindPasswordReset, "c@example.com", "en",
		map[string]string{"token": "tok"}, "reset:1"); err != nil {
		t.Fatal(err)
	}
	_, retried, dead, err := svc.ProcessDue(ctx, 10)
	if err != nil || retried != 1 || dead != 0 {
		t.Fatalf("first retried=%d dead=%d err=%v", retried, dead, err)
	}
	h, _ := svc.Health(ctx, 10)
	if h.Recent[0].LastErrorClass != "smtp_auth" || h.Recent[0].Status != StatusRetry {
		t.Fatalf("health %+v", h.Recent[0])
	}
	now = now.Add(2 * time.Minute) // past 1m backoff
	_, retried, dead, err = svc.ProcessDue(ctx, 10)
	if err != nil || dead != 1 {
		t.Fatalf("second retried=%d dead=%d err=%v", retried, dead, err)
	}
	h, _ = svc.Health(ctx, 10)
	if h.Counts["dead"] != 1 {
		t.Fatalf("counts %+v", h.Counts)
	}
}

func TestRenderLocalesRTLNoTracking(t *testing.T) {
	for _, loc := range []string{"en", "fa", "zh-CN", "ar", "tr", "ru", "de", "vi", "ja"} {
		for _, kind := range []Kind{KindVerifyEmail, KindPasswordReset, KindStaffInvite,
			KindSecurityAlert, KindWithdrawalNotice, KindDepositNotice, KindTicketReply} {
			subj, text, htmlBody := Render(kind, loc, map[string]string{"token": "T", "detail": "<b>x</b>"})
			if subj == "" || text == "" || !strings.Contains(htmlBody, "<p>") {
				t.Fatalf("%s %s empty render", kind, loc)
			}
			if strings.Contains(htmlBody, "<img") || strings.Contains(htmlBody, "<b>x</b>") {
				t.Fatalf("%s %s tracking/unescaped", kind, loc)
			}
		}
	}
	_, _, fa := Render(KindVerifyEmail, "fa", nil)
	if !strings.Contains(fa, `dir="rtl"`) {
		t.Fatal("fa must be rtl")
	}
}
