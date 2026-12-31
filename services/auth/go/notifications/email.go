package notifications

import (
	"bytes"
	"context"
	"fmt"
	"net/smtp"
	"strings"
	"time"
)

type Email struct {
	from             string
	host             string
	port             uint16
	useTLSConnection bool
	extraHeaders     map[string]string
	auth             smtp.Auth
	templates        *Templates
}

func NewEmail(
	host string,
	port uint16,
	useTLSConnection bool,
	auth smtp.Auth,
	from string,
	extraHeaders map[string]string,
	templates *Templates,
) *Email {
	return &Email{
		from:             from,
		host:             host,
		port:             port,
		useTLSConnection: useTLSConnection,
		extraHeaders:     extraHeaders,
		auth:             auth,
		templates:        templates,
	}
}

func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r':
			return -1
		default:
			return r
		}
	}, s)
}

// writeHeader writes a single message header. Every header must go through here
// so that a CR or LF in a value can't start a new header or the body.
func writeHeader(buf *bytes.Buffer, name, value string) {
	fmt.Fprintf(buf, "%s: %s\r\n", sanitize(name), sanitize(value))
}

// ExtractEmail returns the email address from a string that may be formatted
// as "Display Name <email@example.com>" or just "email@example.com".
func ExtractEmail(address string) string {
	if start := strings.Index(address, "<"); start != -1 {
		if end := strings.Index(address[start:], ">"); end != -1 {
			return address[start+1 : start+end]
		}
	}

	return address
}

func (sm *Email) Send(to, subject, contents string, headers map[string]string) error {
	buf := new(bytes.Buffer)
	for k, v := range sm.extraHeaders {
		writeHeader(buf, k, v)
	}

	for k, v := range headers {
		writeHeader(buf, k, v)
	}

	writeHeader(buf, "From", sm.from)
	writeHeader(buf, "To", to)
	writeHeader(buf, "Date", time.Now().Format(time.RFC1123Z))
	writeHeader(buf, "Subject", subject)
	writeHeader(buf, "Content-Type", "text/html; charset=UTF-8")
	buf.WriteString("\r\n")
	buf.WriteString(contents + "\r\n")

	// Extract plain email addresses for SMTP envelope
	fromEmail := ExtractEmail(sm.from)
	toEmail := ExtractEmail(to)

	if err := sendMail(
		sm.host,
		sm.port,
		sm.useTLSConnection,
		sm.auth,
		fromEmail,
		[]string{toEmail},
		buf.Bytes(),
	); err != nil {
		return fmt.Errorf("error sending email: %w", err)
	}

	return nil
}

func (sm *Email) SendEmail(
	ctx context.Context, to string, locale string, templateName TemplateName, data TemplateData,
) error {
	body, subject, err := sm.templates.Render(ctx, locale, templateName, data)
	if err != nil {
		return fmt.Errorf("error rendering email template: %w", err)
	}

	headers := map[string]string{
		"X-Ticket":         data.Ticket,
		"X-Redirect-To":    data.RedirectTo,
		"X-Email-Template": string(templateName),
		"X-Link":           data.Link,
		"X-Entity-Ref-ID":  data.Ticket, // An unique identifier so gmail will not thread the mails
	}

	if err := sm.Send(to, subject, body, headers); err != nil {
		return fmt.Errorf("error sending email: %w", err)
	}

	return nil
}
