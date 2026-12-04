package mail

import (
	"context"
	"log/slog"
)

// LogMailer writes mail to the log instead of sending it.
type LogMailer struct{ log *slog.Logger }

// NewLog returns a mailer that logs each message.
func NewLog(log *slog.Logger) *LogMailer { return &LogMailer{log: log} }

func (m *LogMailer) Send(ctx context.Context, msg Message) error {
	m.log.InfoContext(ctx, "mail", "to", msg.To, "subject", msg.Subject, "text", msg.Text)
	return nil
}
