package provider

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nhost/nhost/services/ai/internal/bearertoken"
)

var (
	errInvalidProviderBaseURL = errors.New("invalid provider base URL")
	errInvalidProviderHeaders = errors.New("invalid provider headers")
	errProviderRedirect       = errors.New("provider redirects are not allowed")
)

type endpointConfiguration struct {
	baseURL         string
	headers         map[string]string
	bearerTokenFile *bearertoken.File
}

func newEndpointConfiguration(
	baseURL string,
	headers map[string]string,
	validateAdapterURL func(string) error,
	forbiddenHeaderPrefixes []string,
	forbiddenHeaders map[string]struct{},
) (endpointConfiguration, error) {
	if err := validateProviderBaseURL(baseURL); err != nil {
		return endpointConfiguration{}, err
	}

	if err := validateAdapterURL(baseURL); err != nil {
		return endpointConfiguration{}, err
	}

	if err := validateProviderHeaders(
		headers,
		forbiddenHeaderPrefixes,
		forbiddenHeaders,
	); err != nil {
		return endpointConfiguration{}, err
	}

	headersCopy := make(map[string]string, len(headers))
	maps.Copy(headersCopy, headers)

	return endpointConfiguration{baseURL: baseURL, headers: headersCopy, bearerTokenFile: nil}, nil
}

func validateProviderBaseURL(baseURL string) error {
	if baseURL == "" || !utf8.ValidString(baseURL) {
		return errInvalidProviderBaseURL
	}

	parsed, err := url.Parse(baseURL)
	if err != nil {
		return errInvalidProviderBaseURL
	}

	if !parsed.IsAbs() || parsed.Opaque != "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		strings.Contains(baseURL, "#") {
		return errInvalidProviderBaseURL
	}

	return nil
}

func validateProviderHeaders(
	headers map[string]string,
	forbiddenPrefixes []string,
	forbiddenHeaders map[string]struct{},
) error {
	seen := make(map[string]struct{}, len(headers))

	for name, value := range headers {
		lowerName := strings.ToLower(name)
		if !validProviderHeaderName(name) || !validProviderHeaderValue(value) {
			return errInvalidProviderHeaders
		}

		if _, ok := seen[lowerName]; ok {
			return errInvalidProviderHeaders
		}

		seen[lowerName] = struct{}{}

		if reservedProviderHeader(lowerName) {
			return errInvalidProviderHeaders
		}

		if _, ok := forbiddenHeaders[lowerName]; ok {
			return errInvalidProviderHeaders
		}

		for _, prefix := range forbiddenPrefixes {
			if strings.HasPrefix(lowerName, prefix) {
				return errInvalidProviderHeaders
			}
		}
	}

	return nil
}

func reservedProviderHeader(name string) bool {
	switch name {
	case "host", "content-length", "content-type", "accept", "connection",
		"keep-alive", "proxy-authenticate", "proxy-authorization", "te",
		"trailer", "transfer-encoding", "upgrade":
		return true
	default:
		return false
	}
}

func validProviderHeaderName(name string) bool {
	if name == "" || !utf8.ValidString(name) {
		return false
	}

	for i := range len(name) {
		char := name[i]
		if ('a' <= char && char <= 'z') || ('A' <= char && char <= 'Z') ||
			('0' <= char && char <= '9') {
			continue
		}

		switch char {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		default:
			return false
		}
	}

	return true
}

func validProviderHeaderValue(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}

	for _, char := range value {
		if unicode.IsControl(char) {
			return false
		}
	}

	return true
}

type providerRedactions struct {
	values      []string
	omitDetails bool
}

func (c endpointConfiguration) logRedactions() providerRedactions {
	// An SDK error can echo a token from any attempt. A startup redaction
	// list cannot cover rotating credentials, so omit free-form details.
	if c.bearerTokenFile != nil {
		return providerRedactions{values: nil, omitDetails: true}
	}

	redactions := make([]string, 0, len(c.headers)+1)

	for name, value := range c.headers {
		if value == "" {
			continue
		}

		redactions = append(redactions, value)

		if strings.EqualFold(name, "authorization") {
			if _, credential, found := strings.Cut(value, " "); found && credential != "" {
				redactions = append(redactions, credential)
			}
		}
	}

	slices.SortFunc(redactions, func(a, b string) int {
		return cmp.Compare(len(b), len(a))
	})

	return providerRedactions{values: slices.Compact(redactions), omitDetails: false}
}

func providerErrorLogValue(err error, redactions providerRedactions) string {
	if redactions.omitDetails {
		if errors.Is(err, bearertoken.ErrTokenFile) {
			return bearertoken.ErrTokenFile.Error()
		}

		return "provider request failed"
	}

	result := err.Error()

	for _, redaction := range redactions.values {
		result = strings.ReplaceAll(result, redaction, "[REDACTED]")
	}

	return result
}

func logProviderError(
	ctx context.Context,
	message string,
	err error,
	redactions providerRedactions,
) {
	slog.ErrorContext(
		ctx,
		message,
		slog.String("error", providerErrorLogValue(err, redactions)),
	)
}

func (c endpointConfiguration) newHTTPClient(transport http.RoundTripper) *http.Client {
	if c.bearerTokenFile != nil {
		transport = c.bearerTokenFile.Wrap(transport)
	}

	return &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errProviderRedirect
		},
		Jar:     nil,
		Timeout: 0,
	}
}
