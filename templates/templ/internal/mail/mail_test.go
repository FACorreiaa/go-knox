package mail_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"app/config"
	"app/internal/mail"
)

type capture struct {
	mu   sync.Mutex
	rcpt []string
	data string
}

// smtpServer is a minimal loopback SMTP server that records one message.
func smtpServer(t *testing.T) (host string, port int, got *capture) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = &capture{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(conn, got)
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port, got
}

func serve(conn net.Conn, got *capture) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	tp := textproto.NewConn(conn)
	_ = tp.PrintfLine("220 test ESMTP")
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			_ = tp.PrintfLine("250 test")
		case strings.HasPrefix(cmd, "MAIL"):
			_ = tp.PrintfLine("250 ok")
		case strings.HasPrefix(cmd, "RCPT"):
			got.mu.Lock()
			got.rcpt = append(got.rcpt, line)
			got.mu.Unlock()
			_ = tp.PrintfLine("250 ok")
		case cmd == "DATA":
			_ = tp.PrintfLine("354 go ahead")
			b, _ := io.ReadAll(tp.DotReader())
			got.mu.Lock()
			got.data = string(b)
			got.mu.Unlock()
			_ = tp.PrintfLine("250 queued")
		case cmd == "QUIT":
			_ = tp.PrintfLine("221 bye")
			return
		default:
			_ = tp.PrintfLine("250 ok")
		}
	}
}

func TestSMTPMailerSendsToLoopbackServer(t *testing.T) {
	host, port, got := smtpServer(t)
	m := mail.NewSMTP(mail.SMTPConfig{Host: host, Port: port, Encryption: "none", FromAddress: "from@app.test", FromName: "App"})
	err := m.Send(context.Background(), mail.Message{To: "a@b.test", Subject: "Hi", Text: "plain", HTML: "<p>html</p>"})
	if err != nil {
		t.Fatal(err)
	}
	got.mu.Lock()
	defer got.mu.Unlock()
	if len(got.rcpt) != 1 || !strings.Contains(got.rcpt[0], "<a@b.test>") {
		t.Fatalf("rcpt = %v", got.rcpt)
	}
	for _, want := range []string{"Subject: Hi", "plain", "<p>html</p>"} {
		if !strings.Contains(got.data, want) {
			t.Errorf("DATA missing %q:\n%s", want, got.data)
		}
	}
}

func TestFromConfigSelectsMailer(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	base := config.Config{AppName: "App", MailHost: "localhost", MailPort: 1025, MailEncryption: "none", MailFromAddress: "a@b.test"}

	c := base
	c.MailMailer = "smtp"
	if m, err := mail.FromConfig(c, log); err != nil {
		t.Fatal(err)
	} else if _, ok := m.(*mail.SMTPMailer); !ok {
		t.Errorf("smtp -> %T", m)
	}
	c.MailMailer = "log"
	if m, err := mail.FromConfig(c, log); err != nil {
		t.Fatal(err)
	} else if _, ok := m.(*mail.LogMailer); !ok {
		t.Errorf("log -> %T", m)
	}
	c.MailMailer = "bogus"
	if _, err := mail.FromConfig(c, log); err == nil {
		t.Error("bogus: want error")
	}
	c.MailMailer, c.MailEncryption = "smtp", "weird"
	if _, err := mail.FromConfig(c, log); err == nil {
		t.Error("bad encryption: want error")
	}
}
