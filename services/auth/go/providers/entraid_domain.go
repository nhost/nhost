package providers

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/auth/go/oidc"
	"golang.org/x/oauth2"
)

const (
	entraPersonalTenant = "9188040d-6c67-4c5b-b112-36a304b66dad"
	entraClockSkew      = 2 * time.Minute
)

var (
	errInvalidEntraToken = errors.New("invalid Entra ID token")
	errNoEntraEvidence   = errors.New("no Entra domain evidence")
)

// ErrEntraClaimMismatch means a token claim is missing or conflicts with the
// app, the configured tenant, the access token or the Graph profile.
var ErrEntraClaimMismatch = errors.New("mismatched Entra ID token claims")

func canonicalEntraTenant(tenant string) bool {
	id, err := uuid.Parse(tenant)
	return err == nil && id != uuid.Nil && tenant == id.String()
}

// Unsupported settings retain their existing OAuth endpoint and UserInfo flow.
func entraAuthority(tenant string) string {
	if tenant == "common" || tenant == "organizations" {
		return tenant
	}

	pin := strings.ToLower(tenant)
	if pin != entraPersonalTenant && canonicalEntraTenant(pin) {
		return pin
	}

	return ""
}

// EntraDomainResolver returns true only for verified domain evidence. A false
// result without an error leaves the Graph profile's verification unchanged.
// An error rejects the exchange; it must not be treated as missing evidence.
type EntraDomainResolver func(context.Context) (bool, error)

// DomainTrustResolver binds one code exchange to its Graph profile. Call the
// resolver only when considering creation or an automatic first link, never
// for a returning identity or an authenticated connect.
func (a *EntraID) DomainTrustResolver(
	token *oauth2.Token,
	profile oidc.Profile,
) EntraDomainResolver {
	raw, accessToken := token.Extra("id_token"), token.AccessToken

	return func(ctx context.Context) (bool, error) {
		if a.authority == "" || profile.EmailVerified != oidc.EmailVerificationStatusUnknown ||
			raw == nil {
			return false, nil
		}

		idToken, ok := raw.(string)
		if !ok || idToken == "" || accessToken == "" || a.ClientID == "" ||
			profile.ProviderUserID == "" {
			return false, errInvalidEntraToken
		}

		return a.verifyDomain(ctx, idToken, accessToken, profile)
	}
}

func (a *EntraID) verifyDomain(
	ctx context.Context, raw, accessToken string, profile oidc.Profile,
) (bool, error) {
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithStrictDecoding(),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(entraClockSkew),
		jwt.WithAudience(a.ClientID),
		jwt.WithSubject(profile.ProviderUserID),
	}

	// Screen malformed claims and binding conflicts even if keys are unavailable.
	// Only Parse checks the clock, after verifying a candidate's signature.
	token, err := jwt.Parse(raw, func(token *jwt.Token) (any, error) {
		if !hasEntraTimeClaims(token.Claims) {
			return nil, errInvalidEntraToken
		}

		subject, err := token.Claims.GetSubject()
		if err != nil || subject != profile.ProviderUserID {
			return nil, ErrEntraClaimMismatch
		}

		kid, err := entraKeyID(token)
		if err != nil {
			return nil, err
		}

		issuer, err := a.screenEvidence(token, accessToken, profile.Email)
		if err != nil {
			return nil, err
		}

		return a.keys.lookup(ctx, kid, issuer)
	}, opts...)
	switch {
	case errors.Is(err, errNoEntraEvidence), errors.Is(err, errEntraKeysUnavailable):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("validating Entra ID token: %w", err)
	default:
		return token.Valid, nil
	}
}

func entraKeyID(token *jwt.Token) (string, error) {
	kid, ok := token.Header["kid"].(string)

	_, critical := token.Header["crit"]
	if !ok || kid == "" || critical || len(token.Signature) < entraMinRSABits/8 ||
		strings.ContainsAny(token.Raw, "\r\n") {
		return "", errInvalidEntraToken
	}

	if encoded, present := token.Header["b64"]; present && encoded != true {
		return "", errInvalidEntraToken
	}

	// jwt uses encoding/json v1, which accepts duplicate names and replaces
	// invalid UTF-8. Reject ambiguous header and claim values before fallback.
	header, rest, _ := strings.Cut(token.Raw, ".")

	payload, _, _ := strings.Cut(rest, ".")
	for _, part := range []string{header, payload} {
		data, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil || !jsontext.Value(data).IsValid() {
			return "", errInvalidEntraToken
		}
	}

	return kid, nil
}

func (a *EntraID) screenEvidence(token *jwt.Token, accessToken, graphEmail string) (string, error) {
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !validEntraBinding(claims, a.ClientID, accessToken) {
		return "", ErrEntraClaimMismatch
	}

	tenant, ok := claims["tid"].(string)
	if !ok || !a.acceptsTenant(tenant) {
		return "", ErrEntraClaimMismatch
	}

	issuer := "https://login.microsoftonline.com/" + tenant + "/v2.0"
	if claims["iss"] != issuer {
		return "", ErrEntraClaimMismatch
	}

	email, isString := claims["email"].(string)
	if _, present := claims["email"]; present && !isString {
		return "", errInvalidEntraToken
	}

	if email != "" && graphEmail != "" && email != graphEmail {
		return "", ErrEntraClaimMismatch
	}

	if tenant == entraPersonalTenant || email == "" || graphEmail == "" ||
		claims["xms_edov"] != true {
		return "", errNoEntraEvidence
	}

	return issuer, nil
}

func (a *EntraID) acceptsTenant(tenant string) bool {
	if !canonicalEntraTenant(tenant) {
		return false
	}

	switch a.authority {
	case "common":
		return true
	case "organizations":
		return tenant != entraPersonalTenant
	default:
		return tenant == a.authority
	}
}

func hasEntraTimeClaims(claims jwt.Claims) bool {
	expires, err := claims.GetExpirationTime()
	if err != nil || expires == nil {
		return false
	}

	// WithIssuedAt checks validity but does not require the claim.
	issued, err := claims.GetIssuedAt()
	if err != nil || issued == nil {
		return false
	}

	_, err = claims.GetNotBefore()

	return err == nil
}

func validEntraBinding(claims jwt.MapClaims, clientID, accessToken string) bool {
	// WithAudience permits multiple audiences; this exchange must be for our client alone.
	audience, err := claims.GetAudience()
	if err != nil || len(audience) != 1 || audience[0] != clientID {
		return false
	}

	if azp, present := claims["azp"]; present && azp != clientID {
		return false
	}

	if hash, present := claims["at_hash"]; present {
		digest := sha256.Sum256([]byte(accessToken))
		return hash == base64.RawURLEncoding.EncodeToString(digest[:sha256.Size/2])
	}

	return true
}
