package oapi

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// Errors describing why an API prefix can't be served. Services wrap them with
// the name of the setting the prefix came from.
var (
	ErrPrefixEscape    = errors.New(`"\" must escape a ":"`)
	ErrPrefixCatchAll  = errors.New(`a "*" catch-all cannot be followed by the API routes`)
	ErrPrefixParamName = errors.New(`a ":" path parameter needs a name`)
	ErrPrefixParams    = errors.New("only one path parameter is allowed per segment")
	ErrPrefixVariable  = errors.New(
		`":{" after the first character, or a prefix that is a single "{name}", ` +
			"is read as an OpenAPI server variable, which the API root prefix cannot define",
	)
	ErrPrefixCaptureGroup = errors.New(
		"an OpenAPI route variable's pattern cannot contain capture groups",
	)
)

// APIPrefixError reports that the API prefix, which an operator configures,
// stopped the request router from being built. Any other build error comes
// from the OpenAPI schema itself.
type APIPrefixError struct {
	Err error
}

func (e *APIPrefixError) Error() string { return e.Err.Error() }

func (e *APIPrefixError) Unwrap() error { return e.Err }

// CanonicalPrefix returns the form of an API prefix that Gin registers routes
// under: cleaned with path.Clean and without a trailing "/". It is empty for
// "" and for a prefix that resolves to "/". Services must use it everywhere the
// prefix is compared with a request path, such as the OpenAPI request matcher
// and path-based middleware, or those comparisons silently miss the routes Gin
// serves. It does not decode escapes, so "%2F" stays inside its segment.
func CanonicalPrefix(prefix string) string {
	if prefix == "" {
		return ""
	}

	return strings.TrimSuffix(path.Clean(prefix), "/")
}

// CheckGinPrefix reports the problems Gin's route tree panics on while
// registering routes under prefix: "\" may only escape ":", a ":" parameter
// needs a name and must be the only wildcard in its segment, and a "*"
// catch-all must end the route. Gin cleans each route with path.Clean before
// registering it; a caller that wants to check exactly what Gin sees passes the
// cleaned prefix.
func CheckGinPrefix(prefix string) error {
	for i := 0; i < len(prefix); i++ {
		switch prefix[i] {
		case '\\':
			if i+1 >= len(prefix) || prefix[i+1] != ':' {
				return ErrPrefixEscape
			}

			i++
		case '*':
			return ErrPrefixCatchAll
		case ':':
			name := prefix[i+1:]
			if end := strings.IndexByte(name, '/'); end >= 0 {
				name = name[:end]
			}

			switch {
			case name == "":
				return ErrPrefixParamName
			case strings.ContainsAny(name, ":*"):
				return ErrPrefixParams
			}

			i += len(name)
		}
	}

	return nil
}

// singleServerVariable is the pinned kin-openapi gorillamux router's pattern
// for a server URL that is one variable.
var singleServerVariable = regexp.MustCompile(`^\{([^{}]+)\}$`)

// checkServerPrefix rejects the prefixes the pinned OpenAPI request router
// (kin-openapi v0.149.0, routers/gorillamux makeServers) reads as server
// variables. The prefix server defines no variables, so the router panics on
// them: a ":{" after the first character is taken for a port variable, and a
// prefix that is one "{name}" for a single-variable URL. Other braces, such as
// "/v1{p}", are gorilla/mux route variables and keep working.
func checkServerPrefix(prefix string) error {
	if strings.Index(prefix, ":{") > 0 || singleServerVariable.MatchString(prefix) {
		return ErrPrefixVariable
	}

	return nil
}

const captureGroupPanicSuffix = " contains capture groups in its regexp. " +
	"Only non-capturing groups are accepted: e.g. (?:pattern) instead of (pattern)"

// compileRequestRouter builds the gorilla/mux matcher for doc. The pinned
// gorilla/mux panics when a route variable's pattern has a capture group; that
// one panic becomes ErrPrefixCaptureGroup, and any other panic propagates.
//
//nolint:nonamedreturns // recover sets err.
func compileRequestRouter(doc *openapi3.T) (compiled *RequestRouter, err error) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}

		message, ok := recovered.(string)
		if !ok || !strings.HasPrefix(message, "route ") ||
			!strings.HasSuffix(message, captureGroupPanicSuffix) {
			panic(recovered)
		}

		compiled, err = nil, ErrPrefixCaptureGroup
	}()

	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		return nil, err //nolint:wrapcheck // Callers add context.
	}

	return &RequestRouter{router: router}, nil
}

// RequestRouter is the compiled OpenAPI request matcher for one schema and API
// prefix. Compiling it validates the prefix, so a service can build it before
// any side effect and attach it to its router once its dependencies are ready.
type RequestRouter struct {
	router routers.Router
}

// NewRequestRouter compiles the request matcher for swagger served under
// apiPrefix, keeping the schema's own servers. It leaves swagger unchanged.
// An error caused by apiPrefix is an *APIPrefixError; any other error comes
// from the schema. A successful build compiles once.
func NewRequestRouter(swagger *openapi3.T, apiPrefix string) (*RequestRouter, error) {
	if swagger == nil {
		return nil, errNilOpenAPISchema
	}

	if err := checkServerPrefix(apiPrefix); err != nil {
		return nil, &APIPrefixError{Err: err}
	}

	compiled, err := compileWithPrefix(swagger, apiPrefix)
	if err == nil {
		return compiled, nil
	}

	// Only a failed build pays for a second compile. If the schema compiles
	// without the prefix, the prefix caused the failure, even when it only
	// conflicts with a variable in one of the schema's real routes.
	if _, schemaErr := compileWithPrefix(swagger, ""); schemaErr != nil {
		return nil, fmt.Errorf("building request router: %w", schemaErr)
	}

	if errors.Is(err, ErrPrefixCaptureGroup) {
		return nil, &APIPrefixError{Err: err}
	}

	return nil, &APIPrefixError{Err: fmt.Errorf("building request router: %w", err)}
}

// compileWithPrefix compiles swagger's routes under its own servers plus
// apiPrefix, without changing swagger.
func compileWithPrefix(swagger *openapi3.T, apiPrefix string) (*RequestRouter, error) {
	doc := *swagger
	doc.Servers = append(openapi3.Servers(nil), swagger.Servers...)
	doc.AddServer(&openapi3.Server{URL: apiPrefix}) //nolint:exhaustruct

	return compileRequestRouter(&doc)
}
