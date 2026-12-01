package services

import (
	"bufio"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
)

// fakeSMTP accepte un message en clair et le restitue.
func fakeSMTP(t *testing.T) (host, port string, received chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	received = make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
		say("220 test")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch cmd := strings.ToUpper(line); {
			case strings.HasPrefix(cmd, "DATA"):
				say("354 go")
				var b strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					b.WriteString(l)
				}
				received <- b.String()
				say("250 ok")
			case strings.HasPrefix(cmd, "QUIT"):
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	host, port, _ = net.SplitHostPort(l.Addr().String())
	return host, port, received
}

func TestEmailSendEncodesAccentsAndBlocksHeaderInjection(t *testing.T) {
	host, port, received := fakeSMTP(t)
	t.Setenv("SMTP_HOST", host)
	t.Setenv("SMTP_PORT", port)
	t.Setenv("SMTP_TLS", "false")
	t.Setenv("MAIL_DEFAULT_SENDER", "GED <ged@exemple.org>")
	if err := NewEmailService().Send("a@exemple.org", "Délégation reçue\r\nBcc: x@y.z", "Échéance dépassée : « contrat »"); err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(<-received))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Fatal("injection d'en-tête")
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || !strings.HasPrefix(subject, "Délégation reçue") {
		t.Fatalf("sujet: %q %v", subject, err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil || !strings.Contains(string(body), "Échéance dépassée : « contrat »") {
		t.Fatalf("corps: %q %v", body, err)
	}
	if msg.Header.Get("Date") == "" || msg.Header.Get("Message-Id") == "" {
		t.Fatal("en-têtes Date / Message-ID absents")
	}
}

func TestEmailRefusesCleartextWhenTLSRequired(t *testing.T) {
	host, port, _ := fakeSMTP(t)
	t.Setenv("SMTP_HOST", host)
	t.Setenv("SMTP_PORT", port)
	t.Setenv("SMTP_TLS", "true")
	if err := NewEmailService().Send("a@exemple.org", "s", "b"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("attendu un refus STARTTLS, obtenu %v", err)
	}
}

func TestAppURL(t *testing.T) {
	t.Setenv("FRONTEND_URL", "https://ged.exemple.org/")
	if got := AppURL("/workflows/approbations"); got != "https://ged.exemple.org/workflows/approbations" {
		t.Fatal(got)
	}
	if got := AppURL("/login"); got != "https://ged.exemple.org/login" {
		t.Fatal(got)
	}
}
