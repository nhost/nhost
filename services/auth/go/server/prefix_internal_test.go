package server

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/oapi"
)

// registrationPanics registers the actual Auth routes without preflight.
func registrationPanics(prefix string) any {
	return recoverPanic(func() {
		registerRoutes(
			gin.New(),
			nil,
			func(*gin.Context) {},
			prefix,
			"",
			func(*gin.Context) {},
			true,
		)
	})
}

func recoverPanic(f func()) (recovered any) { //nolint:nonamedreturns // recover needs it.
	defer func() { recovered = recover() }()

	f()

	return nil
}

// TestCheckGinPrefixMatchesGin keeps checkGinPrefix in step with what Gin
// actually panics on while registering the API routes under the prefix as
// configured.
func TestCheckGinPrefixMatchesGin(t *testing.T) {
	t.Parallel()

	for _, prefix := range []string{
		"", "/v1", "/v1/", "/v1:beta", "/v1{p}", "/v1/:id", `/v1\:beta`, `/a\:b\:c`, "/a:b/c:d", `/a:\b`,
		`/bad\prefix`, `/a\`, `/a\/b`, "/a:", "/a:/b", "/a:b:c", "/a:b*c", "/*prefix", "/a*", "/", "/a/..", "/:id", "/healthz", "/a:x:y/../v1",
	} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()

			ginPanic := registrationPanics(prefix)
			checkErr := checkGinPrefix(prefix)

			if (ginPanic != nil) != (checkErr != nil) {
				t.Errorf("checkGinPrefix(%q) = %v, but Gin registration panic = %v",
					prefix, checkErr, fmt.Sprint(ginPanic))
			}
		})
	}
}

// TestValidatePrefix checks canonicalisation and request matcher construction.
// Accepted prefixes produce a matcher and a canonical form; rejected prefixes
// return an error naming --api-prefix instead of panicking. TestDefinitionRoutes
// exercises served paths for a subset of the accepted forms.
func TestValidatePrefix(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		prefix    string
		canonical string
		want      error // nil: valid
	}{
		{"", "", nil},
		{"/v1", "/v1", nil},
		{"/v1/", "/v1", nil},
		{"/v1:beta", "/v1:beta", nil},
		{`/v1\:beta`, `/v1\:beta`, nil},
		{"/v1{p}", "/v1{p}", nil},
		{"/{p}", "/{p}", nil},
		{"/v1/{p}", "/v1/{p}", nil},
		{"/a{b}c", "/a{b}c", nil},
		{"/v1{x:[a-z]}", "/v1{x:[a-z]}", nil},
		{"/a%20b", "/a%20b", nil},
		// Prefix variables named like the real route variable in /signin/provider/{provider}.
		{"/v1{provider}", "/v1{provider}", nil},
		{"/{provider}", "/{provider}", nil},
		{"/a:x:y/../v1", "/v1", nil},
		{"/v1/./x", "/v1/x", nil},
		{"/v1:{p}", "", oapi.ErrPrefixVariable},
		{"/v1:{p", "", oapi.ErrPrefixVariable},
		{"/v1:{p}x", "", oapi.ErrPrefixVariable},
		{"/v1/:{p}/x", "", oapi.ErrPrefixVariable},
		{"{p}", "", oapi.ErrPrefixVariable},
		{":{p}", "", errPrefixRelative},
		{"v1", "", errPrefixRelative},
		{"/", "", errPrefixRoot},
		{"/a/..", "", errPrefixRoot},
		{"/a:", "", oapi.ErrPrefixParamName},
		{"/a:b:c", "", oapi.ErrPrefixParams},
		{"/*prefix", "", oapi.ErrPrefixCatchAll},
		{`/bad\prefix`, "", oapi.ErrPrefixEscape},
		{"/v1{x:(y)}", "", oapi.ErrPrefixCaptureGroup},
		{"/bad%", "", errAnyPrefix},
		{"/v1}", "", errAnyPrefix},
		{"/{}", "", errAnyPrefix},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			t.Parallel()

			var (
				requestRouter *oapi.RequestRouter
				canonical     string
				err           error
			)

			if recovered := recoverPanic(func() {
				requestRouter, canonical, err = validatePrefix(tc.prefix, "")
			}); recovered != nil {
				t.Fatalf("validatePrefix(%q) panicked: %v", tc.prefix, recovered)
			}

			switch {
			case tc.want == nil:
				if err != nil || requestRouter == nil || canonical != tc.canonical {
					t.Errorf("validatePrefix(%q) = (%v, %q); want a request router at %q",
						tc.prefix, err, canonical, tc.canonical)
				}
			case err == nil || !strings.Contains(err.Error(), "--api-prefix"):
				t.Errorf("validatePrefix(%q) = %v; want an --api-prefix error", tc.prefix, err)
			case !errors.Is(tc.want, errAnyPrefix) && !errors.Is(err, tc.want):
				t.Errorf("validatePrefix(%q) = %v; want %v", tc.prefix, err, tc.want)
			}
		})
	}
}

// errAnyPrefix marks cases where any --api-prefix error is acceptable.
var errAnyPrefix = errors.New("any prefix error")
