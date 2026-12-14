package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/nhost/nhost/services/auth/go/oauth2"
)

var errOAuth2CustomClaims = errors.New("OAuth2 custom claims failed")

// maxGraphQLErrorMessages bounds how many GraphQL error messages a claims
// error carries, so a long error list cannot flood the log.
const maxGraphQLErrorMessages = 5

type oauth2ClaimEntry struct {
	Key        string          `json:"key"`
	Value      string          `json:"value"`
	GrantValue string          `json:"grantValue"`
	Default    json.RawMessage `json:"default"`
}

// OAuth2CustomClaims computes custom claims from a user and an OAuth2 grant.
// It is independent of the session custom claims configuration.
type OAuth2CustomClaims struct {
	user         *CustomClaims
	grant        *CustomClaims
	intersection map[string]bool
	graphqlQuery string
}

// NewOAuth2CustomClaims validates a JSON array of claim entries and builds one
// query for both roots. An empty configuration returns a nil claimer.
func NewOAuth2CustomClaims(
	raw string,
	httpClient *http.Client,
	graphqlURL string,
	interceptors ...RequestInterceptor,
) (*OAuth2CustomClaims, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil //nolint:nilnil // An unset block disables the claimer.
	}

	entries, err := decodeOAuth2ClaimEntries(raw)
	if err != nil {
		return nil, err
	}

	if len(entries) == 0 {
		return nil, nil //nolint:nilnil // Empty arrays and null disable the claimer.
	}

	if strings.TrimSpace(graphqlURL) == "" {
		return nil, fmt.Errorf(
			"%w: OAuth2 access-token custom claims require a GraphQL URL",
			errOAuth2CustomClaims,
		)
	}

	userPaths, grantPaths, defaults, intersections, err := oauth2ClaimPaths(entries)
	if err != nil {
		return nil, err
	}

	user, err := NewCustomClaims(userPaths, httpClient, graphqlURL, defaults, interceptors...)
	if err != nil {
		return nil, fmt.Errorf("building OAuth2 user claims: %w", err)
	}

	grant, err := NewCustomClaims(grantPaths, httpClient, graphqlURL, defaults, interceptors...)
	if err != nil {
		return nil, fmt.Errorf("building OAuth2 grant claims: %w", err)
	}

	userSelection, _, err := customClaimsSelection(userPaths)
	if err != nil {
		return nil, fmt.Errorf("building OAuth2 user selection: %w", err)
	}

	grantSelection, _, err := customClaimsSelection(grantPaths)
	if err != nil {
		return nil, fmt.Errorf("building OAuth2 grant selection: %w", err)
	}

	// Both roots are checked even when all configured paths use just one root.
	userSelection = mergeMaps(map[string]any{"id": nil}, userSelection)
	grantSelection = mergeMaps(map[string]any{"id": nil}, grantSelection)

	return &OAuth2CustomClaims{
		user: user, grant: grant, intersection: intersections,
		graphqlQuery: fmt.Sprintf(
			"query GetOAuth2Claims($userId: uuid!, $grantId: uuid!) { user(id:$userId) %s "+
				"grant: authOauth2Grant(id:$grantId) %s }",
			claimsMapToGraphql(userSelection),
			claimsMapToGraphql(grantSelection),
		),
	}, nil
}

func decodeOAuth2ClaimEntries(raw string) ([]oauth2ClaimEntry, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()

	var entries []oauth2ClaimEntry
	if err := decoder.Decode(&entries); err != nil {
		return nil, fmt.Errorf("parsing OAuth2 access-token custom claims: %w", err)
	}

	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf(
			"%w: unexpected trailing data in OAuth2 access-token custom claims",
			errOAuth2CustomClaims,
		)
	}

	return entries, nil
}

func oauth2ClaimPaths(entries []oauth2ClaimEntry) (
	map[string]string, map[string]string, map[string]any, map[string]bool, error,
) {
	user := make(map[string]string)
	grant := make(map[string]string)
	defaults := make(map[string]any)
	intersections := make(map[string]bool)
	seen := make(map[string]bool)

	for _, entry := range entries {
		key, err := validateOAuth2ClaimEntry(entry, seen)
		if err != nil {
			return nil, nil, nil, nil, err
		}

		seen[strings.TrimPrefix(key, "x-hasura-")] = true
		if entry.Value != "" && entry.GrantValue != "" {
			intersections[key] = true
		}

		if entry.Value != "" {
			user[key] = entry.Value
		}

		if entry.GrantValue != "" {
			grant[key] = entry.GrantValue
		}

		if len(entry.Default) != 0 {
			var value any
			if err := json.Unmarshal(entry.Default, &value); err != nil {
				return nil, nil, nil, nil, fmt.Errorf(
					"parsing default for OAuth2 claim %q: %w",
					key,
					err,
				)
			}

			defaults[key] = value
		}
	}

	return user, grant, defaults, intersections, nil
}

func validateOAuth2ClaimEntry(entry oauth2ClaimEntry, seen map[string]bool) (string, error) {
	key := strings.ToLower(strings.TrimSpace(entry.Key))

	normalized := strings.TrimPrefix(key, "x-hasura-")
	if normalized == "" || seen[normalized] {
		return "", fmt.Errorf(
			"%w: empty or duplicate OAuth2 custom claim key %q",
			errOAuth2CustomClaims,
			entry.Key,
		)
	}

	switch normalized {
	case "allowed-roles", "default-role", "user-id", "user-is-anonymous":
		return "", fmt.Errorf(
			"%w: reserved OAuth2 custom claim key %q",
			errOAuth2CustomClaims,
			entry.Key,
		)
	}

	if entry.Value == "" && entry.GrantValue == "" {
		return "", fmt.Errorf(
			"%w: claim %q requires value or grantValue",
			errOAuth2CustomClaims,
			key,
		)
	}

	if entry.Value != "" && entry.GrantValue != "" {
		if !(jsonPath{path: entry.Value, jpath: nil}).IsArrary() ||
			!(jsonPath{path: entry.GrantValue, jpath: nil}).IsArrary() || len(entry.Default) != 0 {
			return "", fmt.Errorf(
				"%w: claim %q intersection requires two list paths and forbids default",
				errOAuth2CustomClaims,
				key,
			)
		}
	}

	return key, nil
}

// GrantScoped reports whether any configured claim reads from the grant root.
func (c *OAuth2CustomClaims) GrantScoped() bool {
	return len(c.grant.jsonPaths) > 0
}

// GetClaims fetches both roots and computes the configured claims. Query or
// envelope failures are returned even when the response also contains data.
func (c *OAuth2CustomClaims) GetClaims(
	ctx context.Context, userID, grantID string,
) (map[string]any, error) {
	envelope, err := customClaimsRequest(
		ctx,
		c.user.httpclient,
		c.user.graphqlURL,
		c.graphqlQuery,
		map[string]any{"userId": userID, "grantId": grantID},
		true,
		c.user.requestInterceptor,
	)
	if err != nil {
		return nil, fmt.Errorf("fetching OAuth2 custom claims: %w", err)
	}

	if gqlErrors, exists := envelope["errors"]; exists {
		list, ok := gqlErrors.([]any)
		if !ok {
			return nil, fmt.Errorf(
				"%w: OAuth2 custom claims query returned GraphQL errors",
				errOAuth2CustomClaims,
			)
		}

		if len(list) != 0 {
			return nil, fmt.Errorf(
				"%w: OAuth2 custom claims query returned GraphQL errors: %q",
				errOAuth2CustomClaims,
				graphQLErrorMessages(list),
			)
		}
	}

	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf(
			"%w: OAuth2 custom claims response has no data object",
			errOAuth2CustomClaims,
		)
	}

	user, ok := data["user"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf(
			"%w: OAuth2 custom claims response has no user object",
			errOAuth2CustomClaims,
		)
	}

	grantValue, exists := data["grant"]
	if exists && grantValue == nil {
		return nil, oauth2.ErrGrantNotFound
	}

	grant, ok := grantValue.(map[string]any)
	if !ok {
		return nil, fmt.Errorf(
			"%w: OAuth2 custom claims response has no grant object",
			errOAuth2CustomClaims,
		)
	}

	return c.ExtractClaims(user, grant)
}

// graphQLErrorMessages returns the first message strings of a GraphQL errors
// list. Extensions are left out: with the admin secret they can contain the
// SQL statement and its arguments.
func graphQLErrorMessages(list []any) []string {
	messages := make([]string, 0, min(len(list), maxGraphQLErrorMessages))
	for _, item := range list {
		if len(messages) == maxGraphQLErrorMessages {
			break
		}

		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}

		if message, ok := entry["message"].(string); ok {
			messages = append(messages, message)
		}
	}

	return messages
}

// ExtractClaims evaluates paths relative to their respective roots. Intersections
// contain unique scalars in user-path order and are always non-nil lists.
func (c *OAuth2CustomClaims) ExtractClaims(user, grant any) (map[string]any, error) {
	claims, err := c.user.ExtractClaims(user)
	if err != nil {
		return nil, fmt.Errorf("extracting OAuth2 user claims: %w", err)
	}

	grantClaims, err := c.grant.ExtractClaims(grant)
	if err != nil {
		return nil, fmt.Errorf("extracting OAuth2 grant claims: %w", err)
	}

	for key, value := range grantClaims {
		if c.intersection[key] {
			value, err = intersectClaimScalars(claims[key], value)
			if err != nil {
				return nil, fmt.Errorf("intersecting OAuth2 claim %q: %w", key, err)
			}
		}

		claims[key] = value
	}

	return claims, nil
}

func claimScalarSet(value any) (map[string]any, []string, error) {
	set := make(map[string]any)

	order := make([]string, 0)
	if value == nil {
		return set, order, nil
	}

	list := reflect.ValueOf(value)
	if list.Kind() != reflect.Slice {
		return nil, nil, fmt.Errorf(
			"%w: intersection path did not return a list",
			errOAuth2CustomClaims,
		)
	}

	for i := range list.Len() {
		item := list.Index(i).Interface()
		if item != nil {
			// Composite JSON values cannot participate in a scalar intersection.
			switch reflect.TypeOf(item).Kind() { //nolint:exhaustive
			case reflect.Map, reflect.Slice, reflect.Array, reflect.Struct:
				return nil, nil, fmt.Errorf(
					"%w: intersection list contains a non-scalar value",
					errOAuth2CustomClaims,
				)
			}
		}

		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, nil, fmt.Errorf("encoding intersection scalar: %w", err)
		}

		key := string(encoded)
		if _, exists := set[key]; !exists {
			order = append(order, key)
			set[key] = item
		}
	}

	return set, order, nil
}

func intersectClaimScalars(user, grant any) ([]any, error) {
	userSet, order, err := claimScalarSet(user)
	if err != nil {
		return nil, err
	}

	grantSet, _, err := claimScalarSet(grant)
	if err != nil {
		return nil, err
	}

	result := make([]any, 0)
	for _, key := range order {
		if _, exists := grantSet[key]; exists {
			result = append(result, userSet[key])
		}
	}

	return result, nil
}
