package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPublicSlashRedirects(t *testing.T) {
	t.Parallel()

	router := gin.New()
	router.GET("/auth/v1/version", func(*gin.Context) {})
	router.GET("/auth/:first/:second", func(*gin.Context) {})
	router.POST("/auth/v1/version", func(*gin.Context) {})
	router.GET("/auth/client/", func(c *gin.Context) {
		c.Redirect(http.StatusTemporaryRedirect, "https://client.example.test/return")
	})
	router.GET("/auth/login/", func(c *gin.Context) {
		c.Redirect(http.StatusTemporaryRedirect, "/auth/v1/version")
	})

	next := publicSlashRedirects("/auth", router)

	for _, tc := range []struct {
		name, method, path, location string
		ingress                      bool
		code                         int
	}{
		{
			"direct", http.MethodGet, "/auth/v1/version/?a=1&b=2",
			"/auth/v1/version?a=1&b=2", false, http.StatusMovedPermanently,
		},
		{
			"public GET", http.MethodGet, "/auth/v1/version/?a=1&b=2",
			"/v1/version?a=1&b=2", true, http.StatusMovedPermanently,
		},
		{
			"public POST", http.MethodPost, "/auth/v1/version/?a=1&b=2",
			"/v1/version?a=1&b=2", true, http.StatusTemporaryRedirect,
		},
		{
			"client redirect", http.MethodGet, "/auth/client/",
			"https://client.example.test/return", true, http.StatusTemporaryRedirect,
		},
		{
			"same mount redirect", http.MethodGet, "/auth/login/",
			"/auth/v1/version", true, http.StatusTemporaryRedirect,
		},
		{
			"bare mount", http.MethodGet, "/auth/files/%2e%2e/",
			"/auth", true, http.StatusMovedPermanently,
		},
		{
			"second slash", http.MethodGet, "/auth/%2Fevil.com/?#%zz",
			"/auth//evil.com?#%zz", true, http.StatusMovedPermanently,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("X-Forwarded-Prefix", "/incorrect")

			if tc.ingress {
				req.Header.Set(ingressHeader, "1")
			}

			res := httptest.NewRecorder()
			next.ServeHTTP(res, req)

			if loc := res.Header().Get("Location"); res.Code != tc.code || loc != tc.location {
				t.Fatalf("redirect = %d %q, want %d %q", res.Code, loc, tc.code, tc.location)
			}

			if tc.method == http.MethodGet && res.Body.Len() > 0 &&
				!strings.Contains(
					res.Body.String(),
					strings.ReplaceAll(tc.location, "&", "&amp;"),
				) {
				t.Errorf("redirect body links to the wrong path: %s", res.Body.String())
			}
		})
	}
}
