// Package mail sends email. Mail is only sent from queue workers, never
// inline in a request handler.
package mail

import (
	"context"
	"fmt"
	"log/slog"

	"app/config"
)

// Message is one outgoing email. Text is required; HTML is optional.
type Message struct {
	To, Subject, Text, HTML string
}

// Mailer delivers a Message.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// FromConfig builds the mailer named by MAIL_MAILER.
func FromConfig(cfg config.Config, log *slog.Logger) (Mailer, error) {
	switch cfg.MailMailer {
	case "smtp":
		name := cfg.MailFromName
		if name == "" {
			name = cfg.AppName
		}
		enc := cfg.MailEncryption
		switch enc {
		case "none", "starttls", "tls":
		default:
			return nil, fmt.Errorf("unknown MAIL_ENCRYPTION %q (want none, starttls or tls)", enc)
		}
		return NewSMTP(SMTPConfig{
			Host: cfg.MailHost, Port: cfg.MailPort,
			Username: cfg.MailUsername, Password: cfg.MailPassword,
			Encryption:  enc,
			FromAddress: cfg.MailFromAddress, FromName: name,
		}), nil
	case "log":
		return NewLog(log), nil
	default:
		return nil, fmt.Errorf("unknown MAIL_MAILER %q (want smtp or log)", cfg.MailMailer)
	}
}
