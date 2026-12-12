package notify

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GMWalletApp/epusdt/model/mdb"
	"github.com/spf13/viper"
)

func TestEmailSettings(t *testing.T) {
	if _, ok := getSender(mdb.NotificationTypeEmail); !ok {
		t.Fatal("missing payment email sender")
	}
	viper.Set("admin_mfa_key_file", filepath.Join(t.TempDir(), "test.key"))
	t.Cleanup(func() { viper.Set("admin_mfa_key_file", "") })
	cfg := EmailConfig{"smtp.example.test", 465, "tls", "user", "local-test-only", "sender@example.test", "owner@example.test"}
	raw, _ := json.Marshal(cfg)
	saved, err := StoreEmailConfig(string(raw), "")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Password = ""
	cfg.To = "team@example.test"
	raw, _ = json.Marshal(cfg)
	updated, err := StoreEmailConfig(string(raw), saved)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadEmailConfig(updated)
	if err != nil || got.Password != "local-test-only" || got.To != cfg.To {
		t.Fatal("editing recipients lost credentials")
	}
	if _, err := loadEmailConfig(strings.ReplaceAll(updated, "smtp.example.test", "other.example.test")); err == nil {
		t.Fatal("encrypted credentials are not bound to the destination")
	}
	for _, raw := range []string{`{"password":"legacy-secret","other":"legacy-secret"}`, `{"password":"legacy-secret",`} {
		if strings.Contains(PublicEmailConfig(raw), "legacy-secret") {
			t.Fatal("legacy password exposed")
		}
	}
	for _, update := range []func(*EmailConfig){
		func(c *EmailConfig) { c.Security = "none" },
		func(c *EmailConfig) { c.SMTPPort = 0 },
		func(c *EmailConfig) { c.SMTPHost = "https://example.test/" },
		func(c *EmailConfig) { c.To += "\r\nBcc: hidden@example.test" },
		func(c *EmailConfig) { c.From = "no-email" },
		func(c *EmailConfig) { c.To = strings.Repeat("a@example.test,", 10) + "b@example.test" },
	} {
		bad := *got
		update(&bad)
		raw, _ := json.Marshal(bad)
		if _, err := StoreEmailConfig(string(raw), saved); !errors.Is(err, ErrEmailConfig) {
			t.Fatalf("invalid email settings accepted: %v", err)
		}
	}
}

// Drive the SMTP client over an in-memory pipe. Only the test server's
// certificate is trusted. No external SMTP server or real account is used.
func TestEmailDelivery(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	for _, tc := range []struct {
		name, mode, auth string
		wantErr          error
	}{
		{"implicit TLS", "tls", "PLAIN", nil},
		{"STARTTLS", "starttls", "LOGIN", nil},
		{"no STARTTLS", "starttls", "", ErrEmailConnection},
		{"failed auth", "tls", "PLAIN", ErrEmailAuth},
		{"rejected DATA", "tls", "PLAIN", ErrEmailDelivery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := EmailConfig{"example.com", 465, tc.mode, "sender", "test-app-password", "sender@example.test", "a@example.test,b@example.test"}
			client, peer := net.Pipe()
			defer peer.Close()
			deadline := time.Now().Add(4 * time.Second)
			client.SetDeadline(deadline)
			peer.SetDeadline(deadline)
			result := make(chan error, 1)
			go func() {
				defer client.Close()
				result <- cfg.send(client, &tls.Config{ServerName: cfg.SMTPHost, RootCAs: roots, MinVersion: tls.VersionTLS12},
					"USDT-QX 收款成功通知", "<b>收款成功通知</b>\n订单号：<code>QX-77</code>\n实际到账：<code>10.0000 USDT</code>")
			}()
			var conn net.Conn = peer
			upgrade := func() {
				conn = tls.Server(peer, &tls.Config{Certificates: server.TLS.Certificates})
			}
			if tc.mode == "tls" {
				upgrade()
			}
			reader := textproto.NewReader(bufio.NewReader(conn))
			write := func(s string) {
				t.Helper()
				if _, err := io.WriteString(conn, s+"\r\n"); err != nil {
					t.Fatal(err)
				}
			}
			expect := func(prefix string) {
				t.Helper()
				s, err := reader.ReadLine()
				if err != nil || !strings.HasPrefix(s, prefix) {
					t.Fatalf("expected %q, got %q, err=%v", prefix, s, err)
				}
			}
			check := func() {
				t.Helper()
				peer.Close()
				if err := <-result; err != tc.wantErr {
					t.Fatalf("got %v, want %v", err, tc.wantErr)
				}
			}
			write("220 example.com SMTP")
			expect("EHLO ")
			if tc.auth == "" {
				write("250 example.com")
				check()
				return
			}
			if tc.mode == "starttls" {
				write("250-example.com\r\n250 STARTTLS")
				expect("STARTTLS")
				write("220 Ready")
				upgrade()
				reader = textproto.NewReader(bufio.NewReader(conn))
				expect("EHLO ")
			}
			write("250-example.com\r\n250 AUTH " + tc.auth)
			enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
			if tc.auth == "LOGIN" {
				expect("AUTH LOGIN")
				write("334 " + enc("Username:"))
				expect(enc(cfg.Username))
				write("334 " + enc("Password:"))
				expect(enc(cfg.Password))
			} else {
				expect("AUTH PLAIN " + enc("\x00"+cfg.Username+"\x00"+cfg.Password))
			}
			if tc.wantErr == ErrEmailAuth {
				write("535 Invalid " + cfg.Password)
				check()
				return
			}
			write("235 OK")
			for _, command := range []string{"MAIL FROM:<sender@example.test>", "RCPT TO:<a@example.test>", "RCPT TO:<b@example.test>"} {
				expect(command)
				write("250 OK")
			}
			expect("DATA")
			write("354 Send message")
			raw, err := reader.ReadDotBytes()
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantErr == ErrEmailDelivery {
				write("550 Rejected")
			} else {
				write("250 Queued")
				expect("QUIT")
				write("221 Bye")
			}
			check()
			msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
			if err != nil {
				t.Fatal(err)
			}
			subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
			if err != nil || subject != "USDT-QX 收款成功通知" || msg.Header.Get("To") != cfg.To {
				t.Fatal("unexpected email headers", msg.Header)
			}
			if id := msg.Header.Get("Message-ID"); !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@example.test>") {
				t.Fatalf("unexpected Message-ID: %q", id)
			}
			body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
			if err != nil || strings.TrimSpace(string(body)) != "收款成功通知\n订单号：QX-77\n实际到账：10.0000 USDT" {
				t.Fatalf("unexpected message body: %q (%v)", body, err)
			}
		})
	}
}
