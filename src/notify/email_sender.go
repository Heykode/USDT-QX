package notify

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/GMWalletApp/epusdt/model/mdb"
	"github.com/GMWalletApp/epusdt/util/mfa"
	"github.com/GMWalletApp/epusdt/util/security"
)

// EmailConfig is the editor input. Only the encrypted credential is persisted.
type EmailConfig struct {
	SMTPHost string `json:"smtp_host"`
	SMTPPort int    `json:"smtp_port"`
	Security string `json:"security"` // starttls or tls
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	From     string `json:"from"`
	To       string `json:"to"`
}

func init() {
	RegisterSender(mdb.NotificationTypeEmail, sendEmail)
}

type storedEmailConfig struct {
	EmailConfig
	Encrypted string `json:"password_encrypted"`
}

func (cfg EmailConfig) destination() string {
	return strings.Join([]string{"smtp", cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort), cfg.Security, cfg.Username}, "\x00")
}

func loadEmailConfig(raw string) (*EmailConfig, error) {
	var saved storedEmailConfig
	if json.Unmarshal([]byte(raw), &saved) != nil || saved.Encrypted == "" {
		return nil, ErrEmailConfig
	}
	password, err := mfa.OpenNotificationSecret(saved.destination(), saved.Encrypted)
	if err != nil {
		return nil, ErrEmailConfig
	}
	saved.Password = password
	return &saved.EmailConfig, nil
}

func StoreEmailConfig(raw, previous string) (string, error) {
	old, _ := loadEmailConfig(previous)
	cfg, err := parseEmailConfig(raw, old)
	if err != nil {
		return "", err
	}
	encrypted, err := mfa.SealNotificationSecret(cfg.destination(), cfg.Password)
	if err != nil {
		return "", err
	}
	cfg.Password = ""
	buf, err := json.Marshal(storedEmailConfig{*cfg, encrypted})
	return string(buf), err
}

// Whitelist the editor fields, even for malformed legacy rows.
func PublicEmailConfig(raw string) string {
	var saved storedEmailConfig
	if json.Unmarshal([]byte(raw), &saved) != nil {
		return "{}"
	}
	saved.Password = ""
	buf, _ := json.Marshal(struct {
		EmailConfig
		Configured bool `json:"password_configured"`
	}{saved.EmailConfig, saved.Encrypted != ""})
	return string(buf)
}

var (
	ErrEmailConfig     = errors.New("invalid SMTP configuration")
	ErrEmailConnection = errors.New("SMTP connection or TLS negotiation failed")
	ErrEmailAuth       = errors.New("SMTP authentication failed")
	ErrEmailDelivery   = errors.New("SMTP message was not accepted")
)

func parseEmailConfig(raw string, previous *EmailConfig) (*EmailConfig, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, ErrEmptyConfig
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	cfg := new(EmailConfig)
	if err := decoder.Decode(cfg); err != nil {
		return nil, ErrEmailConfig
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, ErrEmailConfig
	}

	cfg.SMTPHost = strings.ToLower(strings.TrimSpace(cfg.SMTPHost))
	cfg.Security = strings.ToLower(strings.TrimSpace(cfg.Security))
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.From = strings.TrimSpace(cfg.From)
	cfg.To = strings.TrimSpace(cfg.To)

	if cfg.Password == "" && previous != nil && cfg.destination() == previous.destination() {
		cfg.Password = previous.Password
	}
	return cfg, cfg.validate()
}

func (cfg *EmailConfig) validate() error {
	for _, field := range []string{cfg.SMTPHost, cfg.Username, cfg.Password, cfg.From, cfg.To} {
		if strings.ContainsAny(field, "\r\n\x00") {
			return ErrEmailConfig
		}
	}
	if cfg.SMTPHost == "" || len(cfg.SMTPHost) > 253 ||
		strings.ContainsAny(cfg.SMTPHost, "\t /\\@%[]") ||
		(cfg.Security != "starttls" && cfg.Security != "tls") ||
		cfg.SMTPPort < 1 || cfg.SMTPPort > 65535 ||
		cfg.Username == "" || len(cfg.Username) > 256 || strings.TrimSpace(cfg.Password) == "" ||
		len(cfg.Password) > 512 || len(cfg.From) > 254 || len(cfg.To) > 900 {
		return ErrEmailConfig
	}
	if net.ParseIP(cfg.SMTPHost) == nil && (strings.Contains(cfg.SMTPHost, ":") || !strings.Contains(cfg.SMTPHost, ".")) {
		return ErrEmailConfig
	}
	if addr, err := mail.ParseAddress(cfg.From); err != nil || addr.Address != cfg.From {
		return ErrEmailConfig
	}
	recipients, err := mail.ParseAddressList(cfg.To)
	if err != nil || len(recipients) == 0 || len(recipients) > 10 {
		return ErrEmailConfig
	}
	for _, recipient := range recipients {
		if recipient.Name != "" || len(recipient.Address) > 254 {
			return ErrEmailConfig
		}
	}
	return nil
}

func sendEmail(configJSON, text string) error {
	subject := "USDT-QX 通知"
	if strings.Contains(text, "<b>收款成功通知</b>") {
		subject = "USDT-QX 收款成功通知"
	}
	return deliverEmail(context.Background(), configJSON, subject, text)
}

func SendTestEmail(ctx context.Context, configJSON string) error {
	return deliverEmail(ctx, configJSON, "USDT-QX 邮件通知测试", "这是一封测试邮件，未产生实际交易。\nThis is a test email. No payment was made.")
}

func deliverEmail(ctx context.Context, configJSON, subject, text string) error {
	cfg, err := loadEmailConfig(configJSON)
	if err != nil || cfg.validate() != nil {
		return ErrEmailConfig
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	address := net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort))
	conn, err := security.DialPublicContext(ctx, "tcp", address)
	if err != nil {
		return ErrEmailConnection
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	tlsConfig := &tls.Config{ServerName: cfg.SMTPHost, MinVersion: tls.VersionTLS12}
	return cfg.send(conn, tlsConfig, subject, text)
}

func (cfg *EmailConfig) send(conn net.Conn, tlsConfig *tls.Config, subject, text string) error {
	if cfg.Security == "tls" {
		tlsConn := tls.Client(conn, tlsConfig)
		if err := tlsConn.Handshake(); err != nil {
			return ErrEmailConnection
		}
		conn = tlsConn
	}

	client, err := smtp.NewClient(conn, cfg.SMTPHost)
	if err != nil {
		return ErrEmailConnection
	}
	defer client.Close()

	if cfg.Security == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return ErrEmailConnection
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return ErrEmailConnection
		}
	}
	// Never include SMTP replies in logs or responses: they can echo credentials.
	ok, methods := client.Extension("AUTH")
	if !ok {
		return ErrEmailAuth
	}
	var auth smtp.Auth
	methods = " " + strings.ToUpper(methods) + " "
	switch {
	case strings.Contains(methods, " PLAIN "):
		auth = smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.SMTPHost)
	case strings.Contains(methods, " LOGIN "):
		auth = &loginAuth{cfg: cfg}
	default:
		return ErrEmailAuth
	}
	if err := client.Auth(auth); err != nil {
		return ErrEmailAuth
	}
	if err := client.Mail(cfg.From); err != nil {
		return ErrEmailDelivery
	}
	recipients, _ := mail.ParseAddressList(cfg.To)
	for _, recipient := range recipients {
		if err := client.Rcpt(recipient.Address); err != nil {
			return ErrEmailDelivery
		}
	}

	writer, err := client.Data()
	if err != nil {
		return ErrEmailDelivery
	}
	headers := strings.Join([]string{
		"From: USDT-QX <" + cfg.From + ">",
		"To: " + cfg.To,
		"Message-ID: <" + rand.Text() + cfg.From[strings.LastIndexByte(cfg.From, '@'):] + ">",
		"Subject: " + mime.QEncoding.Encode("UTF-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: quoted-printable",
		"",
		"",
	}, "\r\n")
	if _, err := io.WriteString(writer, headers); err != nil {
		return ErrEmailDelivery
	}
	body := quotedprintable.NewWriter(writer)
	if _, err := io.WriteString(body, emailPlainText(text)); err != nil || body.Close() != nil || writer.Close() != nil {
		return ErrEmailDelivery
	}
	// A successful DATA response means the SMTP server accepted the message.
	_ = client.Quit()
	return nil
}

// Some SMTP providers advertise LOGIN but not PLAIN.
type loginAuth struct {
	cfg  *EmailConfig
	step int
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS || server.Name != a.cfg.SMTPHost {
		return "", nil, ErrEmailAuth
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.step++
	switch a.step {
	case 1:
		return []byte(a.cfg.Username), nil
	case 2:
		return []byte(a.cfg.Password), nil
	default:
		return nil, ErrEmailAuth
	}
}

// Only remove the formatting used by the payment notification template.
func emailPlainText(raw string) string {
	return html.UnescapeString(strings.NewReplacer("<b>", "", "</b>", "", "<code>", "", "</code>", "").Replace(raw))
}
