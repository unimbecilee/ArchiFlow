package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"log"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"

	"archiflow/backend/internal/jobqueue"

	"github.com/hibiken/asynq"
)

// EmailService envoi SMTP optionnel (SMTP_* ou alias MAIL_* / Brevo).
type EmailService struct {
	enabled  bool
	host     string
	port     string
	user     string
	password string
	from     string
	useTLS   bool
	implicit bool // TLS dès la connexion (port 465)
}

func envFirst(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func envBool(keys ...string) bool {
	for _, k := range keys {
		v := strings.TrimSpace(strings.ToLower(os.Getenv(k)))
		if v == "1" || v == "true" || v == "yes" {
			return true
		}
		if v == "0" || v == "false" || v == "no" {
			return false
		}
	}
	return false
}

func NewEmailService() *EmailService {
	host := envFirst("SMTP_HOST", "MAIL_SERVER")
	from := envFirst("MAIL_DEFAULT_SENDER", "SMTP_FROM")
	if from == "" || strings.HasSuffix(from, "@archiflow.local") {
		if alt := envFirst("SMTP_FROM", "MAIL_DEFAULT_SENDER"); alt != "" && !strings.HasSuffix(alt, "@archiflow.local") {
			from = alt
		} else if from == "" {
			from = "noreply@archiflow.local"
		}
	}
	port := envFirst("SMTP_PORT", "MAIL_PORT")
	if port == "" {
		port = "587"
	}
	implicitTLS := port == "465" || envBool("SMTP_USE_SSL", "MAIL_USE_SSL")
	useTLS := envBool("SMTP_TLS", "SMTP_USE_TLS", "MAIL_USE_TLS")
	if envFirst("SMTP_TLS", "SMTP_USE_TLS", "MAIL_USE_TLS") == "" && port == "587" {
		// Brevo / most relays on 587 expect STARTTLS
		useTLS = true
	}
	s := &EmailService{
		enabled:  host != "",
		host:     host,
		port:     port,
		user:     envFirst("SMTP_USER", "MAIL_USERNAME"),
		password: envFirst("SMTP_PASSWORD", "MAIL_PASSWORD"),
		from:     from,
		useTLS:   useTLS,
		implicit: implicitTLS,
	}
	if s.enabled {
		log.Printf("[email] SMTP enabled host=%s port=%s from=%s tls=%v", s.host, s.port, s.from, s.useTLS)
	} else {
		log.Printf("[email] SMTP disabled (set SMTP_HOST or MAIL_SERVER) — credentials emails logged only")
	}
	return s
}

func (s *EmailService) Enabled() bool {
	return s.enabled
}

func (s *EmailService) Send(to, subject, body string) error {
	if !s.enabled {
		// Ne jamais logger le corps (peut contenir mots de passe / tokens).
		log.Printf("[email stub] to=%s subject=%s body_omitted=true chars=%d", to, subject, len(body))
		return fmt.Errorf("smtp not configured")
	}
	sender, err := mail.ParseAddress(s.from)
	if err != nil {
		return fmt.Errorf("adresse expediteur invalide: %w", err)
	}
	recipient, err := mail.ParseAddress(strings.TrimSpace(to))
	if err != nil {
		return fmt.Errorf("adresse destinataire invalide: %w", err)
	}
	if sender.Name == "" {
		sender.Name = "ArchiFlow"
	}
	msg, err := buildMessage(sender, recipient, subject, body, time.Now())
	if err != nil {
		return err
	}
	if err := s.deliver(sender.Address, recipient.Address, msg); err != nil {
		log.Printf("[email] send failed to=%s: %v", recipient.Address, err)
		return err
	}
	log.Printf("[email] sent to=%s subject=%q", recipient.Address, subject)
	return nil
}

// buildMessage produit un message MIME correct pour des textes accentués.
func buildMessage(from, to *mail.Address, subject, body string, at time.Time) ([]byte, error) {
	// Un titre ne doit pas pouvoir ajouter d'en-têtes.
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	random := make([]byte, 12)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	domain := from.Address[strings.LastIndex(from.Address, "@")+1:]
	var buf bytes.Buffer
	for _, header := range []string{
		"From: " + from.String(),
		"To: " + to.String(),
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + at.Format(time.RFC1123Z),
		fmt.Sprintf("Message-ID: <%x@%s>", random, domain),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: quoted-printable",
	} {
		buf.WriteString(header + "\r\n")
	}
	buf.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&buf)
	if _, err := qp.Write([]byte(body)); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// deliver remet le message au relais ; toutes les étapes sont bornées dans le temps.
func (s *EmailService) deliver(from, to string, msg []byte) error {
	addr := net.JoinHostPort(s.host, s.port)
	tlsConfig := &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
	conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		return err
	}
	if s.implicit {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return err
	}
	defer client.Close()

	if !s.implicit {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsConfig); err != nil {
				return err
			}
		} else if s.useTLS {
			return fmt.Errorf("le serveur SMTP ne propose pas STARTTLS (SMTP_TLS=false pour l'accepter)")
		}
	}
	if s.user != "" {
		if err := client.Auth(smtp.PlainAuth("", s.user, s.password, s.host)); err != nil {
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
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// AppURL construit un lien absolu vers l'application (FRONTEND_URL).
func AppURL(path string) string {
	base := strings.TrimRight(envFirst("FRONTEND_URL"), "/")
	if base == "" {
		base = "http://localhost:3000"
	}
	base = strings.TrimSuffix(base, "/login")
	if path == "" || strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		if path == "" {
			return base
		}
		return path
	}
	return base + "/" + strings.TrimLeft(path, "/")
}

// SendAsync envoie sans bloquer la requête : par la file (avec reprises) si disponible.
func (s *EmailService) SendAsync(to, subject, body string) {
	if !s.enabled {
		return
	}
	if jobqueue.HasClient() {
		task, err := jobqueue.NewEmailSendTask(jobqueue.EmailSendPayload{
			To: []string{to}, Subject: subject, Body: body,
		})
		if err == nil {
			if _, err := jobqueue.Enqueue(context.Background(), task, asynq.MaxRetry(5)); err == nil {
				return
			}
		}
		log.Printf("[email] file indisponible, envoi direct")
	}
	go func() { _ = s.Send(to, subject, body) }()
}

// SendWelcomeCredentials notifies a newly provisioned user (temporary password).
func (s *EmailService) SendWelcomeCredentials(to, firstName, tempPassword, loginURL string) bool {
	name := firstName
	if name == "" {
		name = to
	}
	subject := "ArchiFlow — Vos identifiants de connexion"
	body := fmt.Sprintf(`Bonjour %s,

Voici vos identifiants de connexion ArchiFlow.

URL de connexion : %s
Identifiant : %s
Mot de passe temporaire : %s

À la prochaine connexion, vous devrez choisir un nouveau mot de passe.

Cordialement,
L'équipe ArchiFlow
`, name, loginURL, to, tempPassword)
	if err := s.Send(to, subject, body); err != nil {
		return false
	}
	return true
}
