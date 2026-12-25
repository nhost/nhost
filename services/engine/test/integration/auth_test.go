//go:build integration

package integration_test

import (
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
)

type session struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	User         struct {
		ID string `json:"id"`
	} `json:"user"`
}

type login struct {
	Session session `json:"session"`
}

func (e endpoint) account(t *testing.T) session {
	t.Helper()

	credentials := map[string]string{
		"email":    secret()[:16] + "@example.com",
		"password": secret()[:48],
	}
	signup := e.post(t, "/auth/v1/signup/email-password", credentials)
	created := decode[login](t, send(t, signup, "", 200)).Session
	assert.NotEmpty(t, created.User.ID)
	signin := e.post(t, "/auth/v1/signin/email-password", credentials)
	signin.Header.Set("X-Forwarded-For", "192.0.2.45")
	signed := decode[login](t, send(t, signin, "", 200)).Session
	assert.Equal(t, created.User.ID, signed.User.ID)
	assert.NotEmpty(t, signed.AccessToken)
	assert.NotEmpty(t, signed.RefreshToken)

	return signed
}

func (s *stack) rotate(t *testing.T, user session) session {
	t.Helper()

	const query = `SELECT metadata #>> '{session,ip}' FROM auth.refresh_tokens
        WHERE user_id = :'user_id' ORDER BY created_at DESC LIMIT 1;`

	ip := s.sql(t, query, "-v", "user_id="+user.User.ID)
	assert.Equal(t, "192.0.2.45", ip)

	body := map[string]string{"refreshToken": user.RefreshToken}

	const path = "/auth/v1/token"

	next := decode[session](t, send(t, s.direct.post(t, path, body), "", 200))
	assert.Equal(t, user.User.ID, next.User.ID)

	// Auth fetches the custom claim from Hasura with the admin secret.
	var claims struct {
		jwt.RegisteredClaims

		Hasura struct {
			AccountID string `json:"x-hasura-account-id"`
		} `json:"https://hasura.io/jwt/claims"`
	}

	_, err := jwt.ParseWithClaims(next.AccessToken, &claims, func(*jwt.Token) (any, error) {
		return []byte(s.jwtKey), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	check(t, err)
	assert.Equal(t, user.User.ID, claims.Hasura.AccountID)
	assert.True(
		t,
		next.RefreshToken != "" && next.RefreshToken != user.RefreshToken,
		"refresh token did not rotate",
	)
	send(t, s.direct.post(t, path, body), "", 401)

	return next
}
