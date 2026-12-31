package notifications_test

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/auth/go/notifications"
)

func TestExtractEmail(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "simple email",
			input:    "user@example.com",
			expected: "user@example.com",
		},
		{
			name:     "email with display name",
			input:    "Test User <user@example.com>",
			expected: "user@example.com",
		},
		{
			name:     "malformed email - no closing bracket",
			input:    "Test User <user@example.com",
			expected: "Test User <user@example.com", // No closing bracket, return original
		},
		{
			name:     "email with display name containing brackets",
			input:    "Test (User) <user@example.com>",
			expected: "user@example.com",
		},
		{
			name:     "multiple email addresses in string",
			input:    "user1@example.com, user2@example.com",
			expected: "user1@example.com, user2@example.com", // No brackets, return original
		},
		{
			name:     "complex display name",
			input:    "John Doe, Jr. <john.doe.jr@example.com>",
			expected: "john.doe.jr@example.com",
		},
		{
			name:     "email with subdomain",
			input:    "user@sub.example.com",
			expected: "user@sub.example.com",
		},
		{
			name:     "quoted display name",
			input:    "\"John Doe\" <john@example.com>",
			expected: "john@example.com",
		},
		{
			name:     "email with + character",
			input:    "john+test@example.com",
			expected: "john+test@example.com",
		},
		{
			name:     "email with hyphen in domain",
			input:    "user@ex-ample.com",
			expected: "user@ex-ample.com",
		},
		{
			name:     "email with hyphen in display name",
			input:    "John-Doe <user@ex-ample.com>",
			expected: "user@ex-ample.com",
		},
		{
			name:     "invalid input without @",
			input:    "not an email",
			expected: "not an email", // Returns original if no email found
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Now that ExtractEmail is public, we can test it directly
			result := notifications.ExtractEmail(tc.input)
			if result != tc.expected {
				t.Errorf("ExtractEmail(%q) = %q, want %q", tc.input, result, tc.expected)
			}
		})
	}
}

func TestEmailSend(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		from     string
		to       string
		expected bool
	}{
		{
			name:     "plain email addresses",
			from:     "admin@localhost",
			to:       "recipient@localhost",
			expected: true,
		},
		{
			name:     "formatted email addresses",
			from:     "Administrator <admin@localhost>",
			to:       "Recipient <recipient@localhost>",
			expected: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mail := notifications.NewEmail(
				"localhost",
				1025,
				false,
				smtp.PlainAuth("", "user", "password", "localhost"),
				tc.from,
				map[string]string{
					"x-something": "asd",
				},
				nil,
			)
			headers := map[string]string{
				"x-custom-header": "custom-value",
			}
			err := mail.Send(tc.to, "test", "contents", headers)

			if tc.expected && err != nil {
				t.Fatalf("expected success but got error: %v", err)
			} else if !tc.expected && err == nil {
				t.Fatalf("expected error but got success")
			}
		})
	}
}

func TestEmailSendEmailVerify(t *testing.T) {
	t.Parallel()

	logger := slog.Default()

	templates, err := notifications.NewTemplatesFromFilesystem(
		"../../email-templates/", "en", logger,
	)
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	mail := notifications.NewEmail(
		"localhost",
		1025,
		false,
		smtp.PlainAuth("", "user", "password", "localhost"),
		"admin@localhost",
		map[string]string{
			"x-something": "asd",
		},
		templates,
	)

	cases := []struct {
		name   string
		data   notifications.TemplateData
		locale string
	}{
		{
			name: "",
			data: notifications.TemplateData{
				Link:        "http://link",
				DisplayName: "Display Name",
				Email:       "user@email",
				NewEmail:    "",
				Ticket:      "ticket",
				RedirectTo:  "http://redirect-to",
				Locale:      "en",
				ServerURL:   "http://servier-url",
				ClientURL:   "http://client-url",
			},
			locale: "en",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if err != nil {
				t.Fatalf("error creating mailer: %v", err)
			}

			if err := mail.SendEmail(
				t.Context(),
				"user@localhost",
				tc.locale,
				notifications.TemplateNameEmailVerify,
				tc.data,
			); err != nil {
				t.Fatalf("error sending email: %v", err)
			}
		})
	}
}

type smtpResult struct {
	message string
	err     error
}

// serveSMTP accepts one connection and returns the message sent over it.
func serveSMTP(listener net.Listener) (string, error) {
	conn, err := listener.Accept()
	if err != nil {
		return "", fmt.Errorf("accepting connection: %w", err)
	}

	text := textproto.NewConn(conn)
	defer text.Close()

	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return "", fmt.Errorf("setting deadline: %w", err)
	}

	if err := text.PrintfLine("220 localhost"); err != nil {
		return "", fmt.Errorf("writing greeting: %w", err)
	}

	var message string

	for {
		line, err := text.ReadLine()
		if err != nil {
			return "", fmt.Errorf("reading command: %w", err)
		}

		reply := "250 OK"

		command, _, _ := strings.Cut(line, " ")
		switch command {
		case "EHLO":
			reply = "250 AUTH PLAIN"
		case "AUTH":
			reply = "235 OK"
		case "DATA":
			if err := text.PrintfLine("354 OK"); err != nil {
				return "", fmt.Errorf("writing reply: %w", err)
			}

			b, err := io.ReadAll(text.DotReader())
			if err != nil {
				return "", fmt.Errorf("reading message: %w", err)
			}

			message = string(b)
		case "QUIT":
			reply = "221 OK"
		}

		if err := text.PrintfLine("%s", reply); err != nil {
			return "", fmt.Errorf("writing reply: %w", err)
		}

		if command == "QUIT" {
			return message, nil
		}
	}
}

// startSMTPServer starts a server that receives a single message. It returns
// its port and a function that waits for the message and parses it.
func startSMTPServer(t *testing.T) (uint16, func() (mail.Header, string)) {
	t.Helper()

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("error starting SMTP server: %v", err)
	}

	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected address type: %T", listener.Addr())
	}

	results := make(chan smtpResult, 1)
	done := make(chan struct{})

	go func() {
		defer close(done)

		message, err := serveSMTP(listener)
		results <- smtpResult{message: message, err: err}
	}()

	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Errorf("error closing SMTP server: %v", err)
		}

		<-done
	})

	receive := func() (mail.Header, string) {
		t.Helper()

		result := <-results
		if result.err != nil {
			t.Fatalf("error receiving message: %v", result.err)
		}

		msg, err := mail.ReadMessage(strings.NewReader(result.message))
		if err != nil {
			t.Fatalf("error parsing message: %v", err)
		}

		body, err := io.ReadAll(msg.Body)
		if err != nil {
			t.Fatalf("error reading body: %v", err)
		}

		return msg.Header, string(body)
	}

	return addr.AddrPort().Port(), receive
}

// compareHeaders checks that got has exactly the expected headers and a date.
func compareHeaders(t *testing.T, expected, got mail.Header) {
	t.Helper()

	if _, err := got.Date(); err != nil {
		t.Errorf("unexpected date: %v", err)
	}

	delete(got, "Date")

	if diff := cmp.Diff(expected, got); diff != "" {
		t.Errorf("unexpected headers (-want +got):\n%s", diff)
	}
}

func TestEmailSendHeaderInjection(t *testing.T) {
	t.Parallel()

	const injection = "\r\nBcc: evil@example.com\r\n\r\ninjected"

	cases := []struct {
		name            string
		from            string
		to              string
		subject         string
		extraHeaders    map[string]string
		headers         map[string]string
		expectedHeaders mail.Header
	}{
		{
			name:         "header value",
			from:         "admin@localhost",
			to:           "user@localhost",
			subject:      "test",
			extraHeaders: nil,
			headers:      map[string]string{"X-Custom": "a" + injection},
			expectedHeaders: mail.Header{
				"X-Custom":     {"aBcc: evil@example.cominjected"},
				"From":         {"admin@localhost"},
				"To":           {"user@localhost"},
				"Subject":      {"test"},
				"Content-Type": {"text/html; charset=UTF-8"},
			},
		},
		{
			name:         "header name",
			from:         "admin@localhost",
			to:           "user@localhost",
			subject:      "test",
			extraHeaders: nil,
			headers:      map[string]string{"X-Custom: a\r\nBcc": "evil@example.com"},
			expectedHeaders: mail.Header{
				"X-Custom":     {"aBcc: evil@example.com"},
				"From":         {"admin@localhost"},
				"To":           {"user@localhost"},
				"Subject":      {"test"},
				"Content-Type": {"text/html; charset=UTF-8"},
			},
		},
		{
			name:         "extra header value",
			from:         "admin@localhost",
			to:           "user@localhost",
			subject:      "test",
			extraHeaders: map[string]string{"X-Extra": "a" + injection},
			headers:      nil,
			expectedHeaders: mail.Header{
				"X-Extra":      {"aBcc: evil@example.cominjected"},
				"From":         {"admin@localhost"},
				"To":           {"user@localhost"},
				"Subject":      {"test"},
				"Content-Type": {"text/html; charset=UTF-8"},
			},
		},
		{
			name:         "from, to and subject",
			from:         "Admin\r\nBcc: a <admin@localhost>",
			to:           "User\r\nBcc: a <user@localhost>",
			subject:      "test" + injection,
			extraHeaders: nil,
			headers:      nil,
			expectedHeaders: mail.Header{
				"From":         {"AdminBcc: a <admin@localhost>"},
				"To":           {"UserBcc: a <user@localhost>"},
				"Subject":      {"testBcc: evil@example.cominjected"},
				"Content-Type": {"text/html; charset=UTF-8"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			port, receive := startSMTPServer(t)

			mailer := notifications.NewEmail(
				"127.0.0.1",
				port,
				false,
				smtp.PlainAuth("", "user", "password", "127.0.0.1"),
				tc.from,
				tc.extraHeaders,
				nil,
			)

			if err := mailer.Send(tc.to, tc.subject, "contents", tc.headers); err != nil {
				t.Fatalf("error sending email: %v", err)
			}

			headers, body := receive()
			compareHeaders(t, tc.expectedHeaders, headers)

			if diff := cmp.Diff("contents\n", body); diff != "" {
				t.Errorf("unexpected body (-want +got):\n%s", diff)
			}
		})
	}
}

func TestEmailSendEmailHeaderInjection(t *testing.T) {
	t.Parallel()

	const link = "http://link/?ticket=ticket&type=signin"

	path := writeTemplateFiles(t, map[string]string{
		"en/signin-otp/body.html":   "${ticket}",
		"en/signin-otp/subject.txt": "Code for ${redirectTo}",
	})

	templates, err := notifications.NewTemplatesFromFilesystem(path, "en", slog.Default())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	port, receive := startSMTPServer(t)

	mailer := notifications.NewEmail(
		"127.0.0.1",
		port,
		false,
		smtp.PlainAuth("", "user", "password", "127.0.0.1"),
		"admin@localhost",
		nil,
		templates,
	)

	if err := mailer.SendEmail(
		t.Context(),
		"user@localhost",
		"en",
		notifications.TemplateNameSigninOTP,
		notifications.TemplateData{
			Link:        link,
			DisplayName: "",
			Email:       "user@localhost",
			NewEmail:    "",
			Ticket:      "ticket",
			RedirectTo:  "http://redirect-to/?a\r\nBcc: evil@example.com\r\n\r\ninjected",
			Locale:      "en",
			ServerURL:   "",
			ClientURL:   "",
		},
	); err != nil {
		t.Fatalf("error sending email: %v", err)
	}

	const redirectTo = "http://redirect-to/?aBcc: evil@example.cominjected"

	headers, body := receive()
	compareHeaders(t, mail.Header{
		"X-Ticket":         {"ticket"},
		"X-Redirect-To":    {redirectTo},
		"X-Email-Template": {"signin-otp"},
		"X-Link":           {link},
		"X-Entity-Ref-Id":  {"ticket"},
		"From":             {"admin@localhost"},
		"To":               {"user@localhost"},
		"Subject":          {"Code for " + redirectTo},
		"Content-Type":     {"text/html; charset=UTF-8"},
	}, headers)

	if diff := cmp.Diff("ticket\n", body); diff != "" {
		t.Errorf("unexpected body (-want +got):\n%s", diff)
	}
}
