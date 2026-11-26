package notifier

import (
	"context"
	"fmt"
	"net/smtp"
	"strings"
)

type Message struct {
	To      string
	Subject string
	Body    string
}

type Notifier interface {
	Send(ctx context.Context, msg Message) error
}

type NoopNotifier struct{}

func (NoopNotifier) Send(context.Context, Message) error { return nil }

type SMTPConfig struct {
	Host     string
	Port     string
	Username string
	Password string
	From     string
}

type SMTPEmailNotifier struct {
	cfg SMTPConfig
}

func NewSMTPEmailNotifier(cfg SMTPConfig) *SMTPEmailNotifier {
	return &SMTPEmailNotifier{cfg: cfg}
}

func (n *SMTPEmailNotifier) Send(_ context.Context, msg Message) error {
	addr := n.cfg.Host + ":" + n.cfg.Port
	var auth smtp.Auth
	if n.cfg.Username != "" {
		auth = smtp.PlainAuth("", n.cfg.Username, n.cfg.Password, n.cfg.Host)
	}
	raw := strings.Join([]string{
		"From: " + n.cfg.From,
		"To: " + msg.To,
		"Subject: " + msg.Subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		msg.Body,
	}, "\r\n")
	if err := smtp.SendMail(addr, auth, n.cfg.From, []string{msg.To}, []byte(raw)); err != nil {
		return fmt.Errorf("smtp send: %w", err)
	}
	return nil
}
