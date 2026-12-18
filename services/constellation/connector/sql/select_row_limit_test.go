package sql_test

import (
	"log/slog"
	"testing"

	"github.com/nhost/nhost/services/constellation/connector/sql"
	"github.com/nhost/nhost/services/constellation/connector/sql/graphql/queries/dialect"
	"github.com/nhost/nhost/services/constellation/connector/sql/introspection"
	"github.com/nhost/nhost/services/constellation/connector/sql/mock"
	"github.com/nhost/nhost/services/constellation/metadata"
	"go.uber.org/mock/gomock"
)

func TestHasSelectRowLimit(t *testing.T) {
	t.Parallel()

	for _, backend := range []struct {
		kind, schema string
		dialect      dialect.Dialect
	}{
		{"postgres", "public", dialect.NewPostgresDialect()},
		{"sqlite", "", dialect.NewSQLiteDialect()},
	} {
		t.Run(backend.kind, func(t *testing.T) {
			t.Parallel()

			objects := introspection.NewObjects()
			objects.Schemas[backend.schema] = &introspection.Schema{
				Tables: map[string]*introspection.Table{"items": {
					Schema: backend.schema, Name: "items",
					Columns:     []introspection.Column{{Name: "id", Type: "integer"}},
					PrimaryKeys: []string{"id"},
				}},
			}

			driver := mock.NewMockDriver(gomock.NewController(t))
			driver.EXPECT().Dialect().Return(backend.dialect).AnyTimes()
			driver.EXPECT().Introspect(gomock.Any(), gomock.Any()).Return(objects, nil)
			driver.EXPECT().Close()

			conn, err := sql.NewConnector(t.Context(), driver, &metadata.DatabaseMetadata{
				Kind: backend.kind,
				Tables: []metadata.TableMetadata{{
					Table:         metadata.TableSource{Schema: backend.schema, Name: "items"},
					Configuration: metadata.TableConfiguration{CustomName: "customItems"},
					SelectPermissions: []metadata.SelectPermission{
						selectPermissionWithLimit("limited", new(3)),
						selectPermissionWithLimit("zero", new(0)),
						selectPermissionWithLimit("uncapped", nil),
						selectPermissionWithLimit("invalid", new(-1)),
						selectPermissionWithLimit("admin", new(3)),
					},
				}},
			}, metadata.NewInconsistencies(), slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(conn.Close)

			for _, tt := range []struct {
				name, schema, table, role string
				want                      bool
			}{
				{"limited", backend.schema, "items", "limited", true},
				{"zero", backend.schema, "items", "zero", true},
				{"uncapped", backend.schema, "items", "uncapped", false},
				{"invalid limit reconciled away", backend.schema, "items", "invalid", false},
				{"admin ignores limit", backend.schema, "items", "admin", false},
				{"unknown role", backend.schema, "items", "unknown", false},
				{"unknown table", backend.schema, "absent", "limited", false},
				{"not a custom GraphQL name", backend.schema, "customItems", "limited", false},
				{"wrong schema", "other", "items", "limited", false},
			} {
				t.Run(tt.name, func(t *testing.T) {
					t.Parallel()

					if got := conn.HasSelectRowLimit(tt.schema, tt.table, tt.role); got != tt.want {
						t.Errorf("HasSelectRowLimit(%q, %q, %q) = %t, want %t",
							tt.schema, tt.table, tt.role, got, tt.want)
					}
				})
			}
		})
	}
}

func selectPermissionWithLimit(role string, limit *int) metadata.SelectPermission {
	return metadata.SelectPermission{Role: role, Permission: metadata.SelectPermissionConfig{
		Columns: []string{"id"}, Filter: map[string]any{}, Limit: limit,
	}}
}
