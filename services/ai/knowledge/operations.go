package knowledge

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/nhost/nhost/services/ai/internal/callerheaders"
)

// Shared bounds for explicit lookup schemas.
const (
	MaxSearchResults = maxLimit
	MaxReadBytes     = maxWindow
)

// Operation accepts one bounded JSON object and returns a JSON result.
type Operation func(ctx context.Context, arguments string) (string, error)

// Operations contains only the operations usable by one caller. A nil operation
// is unavailable. The column flags narrow the advertised mutation arguments.
type Operations struct {
	Search, Read, Create, Update, Delete                    Operation
	CreateAlwaysPresent, UpdateAlwaysPresent, UpdateContent bool
}

// Operations discovers request-scoped operations for an authorized agent session.
// Never retain them across requests, including when approving a pending batch.
func (s *Service) Operations(
	ctx context.Context,
	headers http.Header,
	sessionID string,
) (Operations, error) {
	caller := make(http.Header)
	callerheaders.Forward(caller, headers)

	caps, err := s.discover(ctx, caller, autoEmbeddings, storage)
	if err != nil {
		return Operations{}, err
	}

	var ops Operations

	search := len(autoTables(caps.auto)) != 0

	read := search
	for _, a := range caps.sources {
		search = search || a.search || a.semantic && s.managed != nil
		read = read || a.byFilter || a.byPK
	}

	if search {
		ops.Search = bind(caller, defaultSearchRequest, s.search)
	}

	if read {
		ops.Read = bind(caller, defaultReadRequest, s.read)
	}

	if caps.insert != nil {
		ops.CreateAlwaysPresent = caps.insert.scalar("alwaysPresent", "Boolean")
		ops.Create = s.memoryWrite(caller, "insert", caps.insert, sessionID)
	}

	if caps.update != nil {
		ops.UpdateContent = caps.update.scalar("content", "String")
		ops.UpdateAlwaysPresent = caps.update.scalar("alwaysPresent", "Boolean")
		ops.Update = s.memoryWrite(caller, "update", caps.update, "")
	}

	if caps.delete {
		ops.Delete = s.memoryWrite(caller, "delete", nil, "")
	}

	return ops, nil
}

func bind[Q, R any](
	headers http.Header, defaults func() Q, run func(context.Context, http.Header, Q) (*R, error),
) Operation {
	return func(ctx context.Context, arguments string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()

		q := defaults()
		if len(arguments) > requestBytes ||
			jsonv2.Unmarshal([]byte(arguments), &q, jsonv2.RejectUnknownMembers(true)) != nil {
			return "", errInvalid
		}

		result, err := run(ctx, headers, q)
		if err != nil {
			return "", err
		}

		data, err := json.Marshal(result)
		if err != nil {
			return "", fmt.Errorf("encoding Knowledge response: %w", err)
		}

		return string(data), nil
	}
}

// ErrMutationUnconfirmed means Hasura may have committed the mutation. Do not retry.
var ErrMutationUnconfirmed = errors.New("memory write outcome unknown")

type memoryResult struct {
	Affected *int `json:"affected_rows"`
}

func (s *Service) memoryWrite(
	headers http.Header,
	verb string,
	allowed fields,
	sessionID string,
) Operation {
	t := s.tables[memory]
	root := t.mutation(verb)

	var query string
	switch verb {
	case "insert":
		query = fmt.Sprintf(`mutation CreateMemory($values:%s_insert_input!) {
  result: %s(objects:[$values]) { affected_rows }
}`, t.list, root)
	case "update":
		query = fmt.Sprintf(`mutation UpdateMemory($id:uuid!, $values:%s_set_input!) {
  result: %s(where:{id:{_eq:$id}}, _set:$values) { affected_rows }
}`, t.list, root)
	case "delete":
		query = fmt.Sprintf(`mutation DeleteMemory($id:uuid!) {
  result: %s(where:{id:{_eq:$id}}) { affected_rows }
}`, root)
	}

	return bind(
		headers,
		func() memoryInput { return nil },
		func(ctx context.Context, h http.Header, input memoryInput) (*memoryResult, error) {
			variables, err := input.variables(verb, allowed, sessionID)
			if err != nil {
				return nil, err
			}

			data, err := s.client.execute(ctx, h, query, variables)
			if errors.Is(err, errCredentials) || errors.Is(err, errGraphQLRejected) {
				return nil, err
			}

			var response struct {
				Result memoryResult `json:"result"`
			}
			if err != nil || json.Unmarshal(data, &response) != nil ||
				response.Result.Affected == nil ||
				*response.Result.Affected < 0 ||
				*response.Result.Affected > 1 {
				return nil, ErrMutationUnconfirmed
			}

			return &response.Result, nil
		},
	)
}

// Use presence, not zero values, so false is an edit and null isn't omission.
// Build a new input rather than passing model-supplied fields through to Hasura.
type memoryInput map[string]any

func (input memoryInput) variables(
	verb string,
	allowed fields,
	sessionID string,
) (map[string]any, error) {
	variables := make(map[string]any)
	if verb != "insert" {
		id, _ := input["id"].(string)
		if !validID(id) {
			return nil, errInvalid
		}

		variables["id"] = id

		delete(input, "id")
	}

	values, err := input.changes(verb, allowed)
	if err != nil {
		return nil, err
	}

	if sessionID != "" && allowed.scalar("sessionID", "uuid") {
		values["sessionID"] = sessionID
	}

	if len(values) > 0 {
		variables["values"] = values
	}

	return variables, nil
}

func (input memoryInput) changes(verb string, allowed fields) (map[string]any, error) {
	const maxMemoryBytes = 8 << 10

	values := make(map[string]any)
	if content, exists := input["content"]; exists || verb == "insert" {
		text, _ := content.(string)
		if !allowed.scalar("content", "String") || len(text) > maxMemoryBytes ||
			strings.TrimSpace(text) == "" || strings.ContainsRune(text, 0) {
			return nil, errInvalid
		}

		values["content"] = text

		delete(input, "content")
	}

	if value, exists := input["always_present"]; exists {
		pin, ok := value.(bool)
		if !ok || !allowed.scalar("alwaysPresent", "Boolean") {
			return nil, errInvalid
		}

		values["alwaysPresent"] = pin

		delete(input, "always_present")
	}

	if len(input) != 0 || verb == "update" && len(values) == 0 {
		return nil, errInvalid
	}

	return values, nil
}
