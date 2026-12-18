package providers

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/big"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
)

const (
	entraKeysURL         = "https://login.microsoftonline.com/common/discovery/v2.0/keys"
	entraIssuerTemplate  = "https://login.microsoftonline.com/{tenantid}/v2.0"
	entraKeyTimeout      = 10 * time.Second
	entraMaxKeyBytes     = 1 << 20
	entraKeyLifetime     = time.Hour
	entraRefreshInterval = 5 * time.Minute
	entraMinRSABits      = 2048
)

var (
	errEntraKeysUnavailable = errors.New("unavailable Entra signing keys")
	errEntraKeysTransport   = errors.New("transport failure fetching Entra signing keys")
)

// ErrEntraSigningKeyMismatch means Microsoft's current keys don't include one
// that fits the token, for example because the app uses its own signing key.
var ErrEntraSigningKeyMismatch = errors.New("no unique compatible Entra signing key")

// entraKeyStatusError records a non-success response without its body.
type entraKeyStatusError int

func (e entraKeyStatusError) Error() string {
	return fmt.Sprintf("unexpected Entra signing keys HTTP status %d", int(e))
}

// EntraKeyTransport sends requests to Microsoft's common signing key endpoint.
//
//go:generate mockgen -package mock -destination mock/entraid_keys.go . EntraKeyTransport
type EntraKeyTransport interface {
	RoundTrip(req *http.Request) (*http.Response, error)
}

type entraKeyCache struct {
	transport  EntraKeyTransport
	logger     *slog.Logger
	mu         sync.Mutex
	keys       map[string][]entraSigningKey
	expires    time.Time
	retryAt    time.Time
	lastErr    error
	refreshing chan struct{}
}

func newEntraKeyCache(transport EntraKeyTransport) *entraKeyCache {
	return &entraKeyCache{
		transport:  transport,
		logger:     slog.Default(),
		mu:         sync.Mutex{},
		keys:       nil,
		expires:    time.Time{},
		retryAt:    time.Time{},
		lastErr:    nil,
		refreshing: nil,
	}
}

func (c *entraKeyCache) lookup(ctx context.Context, kid, issuer string) (*rsa.PublicKey, error) {
	for {
		c.mu.Lock()

		now := time.Now()
		if keys, found := c.keys[kid]; found && now.Before(c.expires) {
			c.mu.Unlock()
			return selectEntraKey(keys, issuer)
		}

		if now.Before(c.retryAt) {
			err := c.lastErr
			c.mu.Unlock()

			if err != nil {
				return nil, fmt.Errorf("%w: %w", errEntraKeysUnavailable, err)
			}

			return nil, ErrEntraSigningKeyMismatch
		}

		// No per-kid state: even a flood of distinct unknown kids shares one
		// bounded refresh. A canceled waiter cannot poison the cache for others.
		if c.refreshing == nil {
			c.refreshing = make(chan struct{})
			go c.refresh() //nolint:contextcheck,gosec // Must not use the request context; see refresh.
		}

		done := c.refreshing
		c.mu.Unlock()

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for Entra signing keys: %w", ctx.Err())
		case <-done:
		}
	}
}

// refresh can outlive the request that starts it, so it must not use that
// request's context. Gin reuses contexts once their handlers return, so even
// reading a value would be a data race.
func (c *entraKeyCache) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), entraKeyTimeout)
	defer cancel()

	keys, err := fetchEntraKeys(ctx, c.transport)
	if err != nil {
		// Log before waking waiters so each failed refresh logs exactly once.
		c.logger.WarnContext(
			ctx,
			"Entra signing keys unavailable, treating email domains as unverified",
			entraKeyFailure(err)...,
		)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// A failed rotation check must never extend the previous keys' lifetime.
	now := time.Now()
	if err == nil {
		c.keys = keys
		c.expires = now.Add(entraKeyLifetime)
	}

	c.lastErr = err
	c.retryAt = now.Add(entraRefreshInterval)
	close(c.refreshing)
	c.refreshing = nil
}

func fetchEntraKeys(
	ctx context.Context,
	transport EntraKeyTransport,
) (map[string][]entraSigningKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, entraKeysURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating Entra keys request: %w", err)
	}

	client := &http.Client{ //nolint:exhaustruct // No cookies; the request context bounds the entire fetch.
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errEntraKeysTransport, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"%w: %w",
			errEntraKeysUnavailable,
			entraKeyStatusError(resp.StatusCode),
		)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, entraMaxKeyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: reading response: %w", errEntraKeysTransport, err)
	}

	if len(data) > entraMaxKeyBytes {
		return nil, errEntraKeysUnavailable
	}

	return decodeEntraKeys(data)
}

// entraKeyFailure maps a refresh error to fixed log attributes. The wrapped
// error is never logged, so no response or transport detail reaches the record.
func entraKeyFailure(err error) []any {
	var (
		status entraKeyStatusError
		netErr net.Error
	)

	switch {
	case errors.As(err, &status):
		return []any{slog.String("reason", "http_status"), slog.Int("status", int(status))}
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return []any{slog.String("reason", "timeout")}
	case errors.Is(err, errEntraKeysTransport):
		return []any{slog.String("reason", "network")}
	default:
		return []any{slog.String("reason", "invalid_response")}
	}
}

type entraJWK struct {
	ID         string   `json:"kid"`
	Issuer     string   `json:"issuer"`
	Type       string   `json:"kty"`
	Use        string   `json:"use"`
	Operations []string `json:"key_ops"`
	Algorithm  string   `json:"alg"`
	Modulus    string   `json:"n"`
	Exponent   string   `json:"e"`
}

type entraSigningKey struct {
	issuer string
	public *rsa.PublicKey
}

func decodeEntraKeys(data []byte) (map[string][]entraSigningKey, error) {
	var set struct {
		Keys []entraJWK `json:"keys"`
	}
	if err := json.Unmarshal(data, &set); err != nil {
		return nil, fmt.Errorf("decoding Entra keys: %w", err)
	}

	keys := make(map[string][]entraSigningKey)
	for _, key := range set.Keys {
		if key.ID == "" || key.Type == "" {
			continue
		}

		// Retain known IDs even when the key is unsuitable for RS256. Only
		// an unknown ID can trigger an early refresh.
		if signingKey, ok := key.signingKey(); ok {
			keys[key.ID] = append(keys[key.ID], signingKey)
		}
	}

	if len(keys) == 0 {
		return nil, errEntraKeysUnavailable
	}

	return keys, nil
}

func decodeEntraInteger(value string) *big.Int {
	data, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || len(data) == 0 || data[0] == 0 {
		return nil
	}

	return new(big.Int).SetBytes(data)
}

func (key entraJWK) signingKey() (entraSigningKey, bool) {
	result := entraSigningKey{issuer: key.Issuer, public: nil}
	if key.Type != "RSA" || (key.Use != "" && key.Use != "sig") ||
		(key.Algorithm != "" && key.Algorithm != "RS256") ||
		(key.Operations != nil && !slices.Contains(key.Operations, "verify")) {
		return result, true
	}

	n, e := decodeEntraInteger(key.Modulus), decodeEntraInteger(key.Exponent)
	if n == nil || e == nil {
		return result, false
	}

	if validEntraRSA(n, e) {
		result.public = &rsa.PublicKey{N: n, E: int(e.Int64())}
	}

	return result, true
}

func validEntraRSA(n, e *big.Int) bool {
	return n.BitLen() >= entraMinRSABits && n.Bit(0) == 1 && e.IsInt64() &&
		e.Int64() > 1 && e.Int64() <= math.MaxInt32 && e.Bit(0) == 1
}

func selectEntraKey(keys []entraSigningKey, issuer string) (*rsa.PublicKey, error) {
	var match *rsa.PublicKey
	for _, key := range keys {
		if key.public == nil || (key.issuer != issuer && key.issuer != entraIssuerTemplate) {
			continue
		}

		if match != nil {
			return nil, ErrEntraSigningKeyMismatch
		}

		match = key.public
	}

	if match == nil {
		return nil, ErrEntraSigningKeyMismatch
	}

	return match, nil
}
