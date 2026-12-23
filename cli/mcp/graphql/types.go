package graphql

import "github.com/nhost/nhost/internal/lib/graphqlschema"

// Response is the envelope shared by queries and introspection.
type Response[T any] = graphqlschema.Response[T]
