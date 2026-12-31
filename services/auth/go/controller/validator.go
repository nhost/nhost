//go:generate mockgen -package mock -destination mock/validator.go --source=validator.go
package controller

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/gobwas/glob"
)

func ValidateRedirectTo(
	allowedRedirectURLs []string,
) (
	func(redirectTo string) bool,
	error,
) {
	regexpContainsPort := regexp.MustCompile(`https?://[^/]+(:\d+)(.*)`)
	regexpAddPort := regexp.MustCompile(`(https?://[^/]+)(.*)`)

	matches := make([]glob.Glob, 0, len(allowedRedirectURLs))
	for _, u := range allowedRedirectURLs {
		// we want to allow any subpath of the allowed URL
		switch {
		case strings.HasSuffix(u, "/**"):
		case strings.HasSuffix(u, "/*"):
			u += "*"
		case strings.HasSuffix(u, "/"):
			u += "**"
		default:
			u += "/**"
		}

		defaultPort := "80"
		if strings.HasPrefix(u, "https://") {
			defaultPort = "443"
		}

		// we need to account for default ports
		if !regexpContainsPort.MatchString(u) {
			u := regexpAddPort.ReplaceAllString(u, fmt.Sprintf("$1:%s$2", defaultPort))

			m, err := glob.Compile(u, '.', '/')
			if err != nil {
				return nil, fmt.Errorf("error compiling glob: %w", err)
			}

			matches = append(matches, m)
		}

		m, err := glob.Compile(u, '.', '/')
		if err != nil {
			return nil, fmt.Errorf("error compiling glob: %w", err)
		}

		matches = append(matches, m)
	}

	return func(redirectTo string) bool {
		if strings.ContainsFunc(redirectTo, unicode.IsControl) {
			return false
		}

		if len(matches) == 0 {
			return true
		}

		redirectToClean, _, _ := strings.Cut(redirectTo, "#")
		redirectToClean, _, _ = strings.Cut(redirectToClean, "?")

		for _, m := range matches {
			if m.Match(redirectToClean) || m.Match(redirectToClean+"/") {
				return true
			}
		}

		return false
	}, nil
}

func ValidateEmail(
	blockedEmailDomains []string,
	blockedEmails []string,
	allowedEmailDomains []string,
	allowedEmails []string,
) func(email string) bool {
	return func(email string) bool {
		parts := strings.Split(email, "@")
		if len(parts) != 2 { //nolint:mnd
			return false
		}

		domain := parts[1]
		matchesEmail := func(candidate string) bool { return strings.EqualFold(candidate, email) }
		matchesDomain := func(candidate string) bool { return strings.EqualFold(candidate, domain) }

		if slices.ContainsFunc(blockedEmails, matchesEmail) {
			return false
		}

		if slices.ContainsFunc(allowedEmails, matchesEmail) {
			return true
		}

		if slices.ContainsFunc(blockedEmailDomains, matchesDomain) {
			return false
		}

		if slices.ContainsFunc(allowedEmailDomains, matchesDomain) {
			return true
		}

		return len(allowedEmailDomains) == 0 && len(allowedEmails) == 0
	}
}
