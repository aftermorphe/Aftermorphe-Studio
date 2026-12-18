// Package mail sends plain-text email over SMTP with STARTTLS (port 587) or
// implicit TLS (port 465). Gmail works with an app password.
package mail

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// SMTP is a mail server account.
type SMTP struct {
	Host string
	Port int
	User string
	Pass string
	From string // defaults to User
}

func clean(s string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(s) } // no header injection

// Send delivers one plain-text message.
func (m SMTP) Send(ctx context.Context, to, subject, body string) error {
	if m.Host == "" || m.User == "" || m.Pass == "" {
		return errors.New("email is not configured")
	}
	port := m.Port
	if port == 0 {
		port = 587
	}
	from := m.From
	if from == "" {
		from = m.User
	}
	addr := net.JoinHostPort(m.Host, fmt.Sprint(port))
	d := net.Dialer{Timeout: 10 * time.Second}
	tlsCfg := &tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	var err error
	if port == 465 {
		conn, err = tls.DialWithDialer(&d, "tcp", addr, tlsCfg)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	deadline := time.Now().Add(30 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if port != 465 {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("mail server does not offer STARTTLS")
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if err := c.Auth(smtp.PlainAuth("", m.User, m.Pass, m.Host)); err != nil {
		return fmt.Errorf("mail login: %w", err)
	}
	if err := c.Mail(clean(from)); err != nil {
		return err
	}
	if err := c.Rcpt(clean(to)); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	fromA, err := mail.ParseAddress(clean(from))
	if err != nil {
		return fmt.Errorf("sender address: %w", err)
	}
	toA, err := mail.ParseAddress(clean(to))
	if err != nil {
		return fmt.Errorf("recipient address: %w", err)
	}
	fromA.Name = "Aftermorphe Studio"
	msg := "From: " + fromA.String() + "\r\n" +
		"To: " + toA.String() + "\r\n" +
		"Subject: " + mime.QEncoding.Encode("utf-8", clean(subject)) + "\r\n" +
		"Date: " + time.Now().Format(time.RFC1123Z) + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		encodeBody(body)
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// encodeBody sends the text as base64 in 76-character lines, so nothing in
// it (stray CR or LF, a lone ".", header-like lines) can reach the SMTP
// conversation or the message headers. Control characters other than tab
// and newline are dropped first.
func encodeBody(body string) string {
	body = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (r >= 0x20 && r != 0x7f) {
			return r
		}
		return -1
	}, body)
	enc := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(body, "\n", "\r\n")))
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return b.String()
}
