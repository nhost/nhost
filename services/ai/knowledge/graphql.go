// Package knowledge retrieves content with the caller's current Hasura permissions.
package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/nhost/nhost/services/ai/internal/callerheaders"
)

const (
	graphqlTimeout       = 10 * time.Second
	graphqlConnections   = 8
	graphqlHeaderLimit   = 64 << 10
	graphqlRequestLimit  = 1 << 20
	graphqlResponseLimit = 8 << 20
)

var (
	errGraphQLURL         = errors.New("invalid Hasura GraphQL endpoint")
	errCredentials        = errors.New("caller credentials rejected by Hasura")
	errGraphQLUnavailable = errors.New("request to Hasura failed")
	errGraphQLRejected    = fmt.Errorf("operation rejected: %w", errGraphQLUnavailable)
	errGraphQLLimit       = errors.New("request or response exceeds the GraphQL size limit")
)

//go:generate mockgen -package mock -destination mock/http_doer.go . httpDoer
type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type graphqlClient struct {
	endpoint string
	http     httpDoer
}

func newGraphQLClient(endpoint string) (*graphqlClient, error) {
	// Hasura is operator-configured and may be private. Don't let URL userinfo
	// implicitly supply Basic auth or an ambient proxy receive caller headers.
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errGraphQLURL
	}

	return &graphqlClient{
		endpoint: endpoint,
		http: &http.Client{ //nolint:exhaustruct // No cookie jar or shared service transport.
			Timeout: graphqlTimeout,
			Transport: &http.Transport{ //nolint:exhaustruct // Connect directly to the configured endpoint.
				MaxConnsPerHost:        graphqlConnections,
				MaxResponseHeaderBytes: graphqlHeaderLimit,
				IdleConnTimeout:        graphqlTimeout,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// A source gets one transfer budget across all pages, including JSON escaping
// and the response envelope. Never share a budget between callers or sources.
type transfer struct {
	client    *graphqlClient
	headers   http.Header
	remaining int64
}

func (c *graphqlClient) transfer(headers http.Header) *transfer {
	return &transfer{client: c, headers: headers, remaining: graphqlResponseLimit}
}

func (c *graphqlClient) execute(
	ctx context.Context, headers http.Header, query string, variables map[string]any,
) (json.RawMessage, error) {
	return c.transfer(headers).execute(ctx, query, variables)
}

func (t *transfer) execute(
	ctx context.Context, query string, variables map[string]any,
) (json.RawMessage, error) {
	return t.executeLimited(ctx, query, variables, graphqlResponseLimit)
}

func (t *transfer) executeLimited(
	ctx context.Context, query string, variables map[string]any, responseLimit int64,
) (json.RawMessage, error) {
	if t.remaining <= 0 {
		return nil, errGraphQLLimit
	}

	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, errGraphQLUnavailable
	}

	if len(body) > graphqlRequestLimit {
		return nil, errGraphQLLimit
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		t.client.endpoint,
		bytes.NewReader(body),
	)
	if err != nil {
		return nil, errGraphQLUnavailable
	}

	req.Header.Set("Content-Type", "application/json")
	callerheaders.Forward(req.Header, t.headers)

	resp, err := t.client.http.Do(req)
	if err != nil {
		return nil, transportError(err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errCredentials
	case http.StatusOK:
		// Charge even a discarded page (including the overflow probe) to
		// the same source budget as any subsequent smaller request.
		allowance := min(t.remaining, responseLimit) + 1
		r := &io.LimitedReader{R: resp.Body, N: allowance}
		data, err := readGraphQLResponse(r)

		t.remaining -= allowance - r.N
		if r.N == 0 {
			return nil, errGraphQLLimit
		}

		return data, err
	default:
		return nil, errGraphQLUnavailable
	}
}

// Transport errors can include the endpoint, headers or upstream error text.
func transportError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errGraphQLUnavailable
	}
}

func readGraphQLResponse(r io.Reader) (json.RawMessage, error) {
	body, err := io.ReadAll(io.LimitReader(r, graphqlResponseLimit+1))
	if err != nil {
		return nil, transportError(err)
	}

	if len(body) > graphqlResponseLimit {
		return nil, errGraphQLLimit
	}

	var response struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, errGraphQLUnavailable
	}

	// Hasura commonly returns HTTP 200 on authentication failures. Never
	// release even partial data, or surface upstream messages to callers.
	rejected := false
	for _, gqlErr := range response.Errors {
		switch gqlErr.Extensions.Code {
		case "invalid-jwt",
			"invalid-headers",
			"jwt-invalid-claims",
			"jwt-missing-role-claims",
			"access-denied":
			return nil, errCredentials
		case "permission-error", "validation-failed", "constraint-violation":
			rejected = true
		}
	}

	// Distinguish an explicit rejection from a lost mutation response.
	// A partial response is not evidence that the write rolled back.
	if rejected && (len(response.Data) == 0 || string(response.Data) == "null") {
		return nil, errGraphQLRejected
	}

	if len(response.Errors) != 0 || len(response.Data) == 0 || response.Data[0] != '{' {
		return nil, errGraphQLUnavailable
	}

	return response.Data, nil
}
