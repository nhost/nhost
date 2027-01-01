//nolint:revive,nolintlint // package name "sql" shadows database/sql; this package never imports it.
package sql

import (
	"testing"

	"github.com/nhost/nhost/services/constellation/metadata"
)

// TestReconcileMetadata_SelectPermissionLimits verifies that only a negative
// select-permission limit drops its permission (recorded as a
// select_permission inconsistency), while absent, zero and positive limits
// keep serving unchanged.
func TestReconcileMetadata_SelectPermissionLimits(t *testing.T) {
	t.Parallel()

	limit := func(v int) *int { return &v }

	tests := []struct {
		name     string
		limit    *int
		wantKept bool
	}{
		{name: "absent", limit: nil, wantKept: true},
		{name: "zero", limit: limit(0), wantKept: true},
		{name: "positive", limit: limit(10), wantKept: true},
		{name: "negative", limit: limit(-1), wantKept: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dbMeta := &metadata.DatabaseMetadata{ //nolint:exhaustruct
				Name: "default",
				Tables: []metadata.TableMetadata{ //nolint:exhaustruct
					{
						Table: metadata.TableSource{Schema: "public", Name: "users"},
						SelectPermissions: []metadata.SelectPermission{
							{
								Role: "user",
								Permission: metadata.SelectPermissionConfig{ //nolint:exhaustruct
									Columns: []string{"id"},
									Limit:   tt.limit,
								},
							},
							{
								Role: "editor",
								Permission: metadata.SelectPermissionConfig{ //nolint:exhaustruct
									Columns: []string{"id"},
								},
							},
						},
					},
				},
			}

			inc := metadata.NewInconsistencies()

			out := reconcileMetadata(t.Context(), nil, inc, dbMeta, makeObjects())

			perms := out.Tables[0].SelectPermissions

			var kept bool

			for _, p := range perms {
				if p.Role == "user" {
					kept = true
				}
			}

			if kept != tt.wantKept {
				t.Fatalf("user select permission kept = %v, want %v", kept, tt.wantKept)
			}

			if len(perms) == 0 || perms[len(perms)-1].Role != "editor" {
				t.Errorf("editor select permission should survive, got %+v", perms)
			}

			if tt.wantKept {
				if snapshot := inc.Snapshot(); len(snapshot) != 0 {
					t.Errorf("unexpected inconsistencies: %+v", snapshot)
				}

				return
			}

			mustHaveInconsistency(t, inc, "select_permission",
				"public.users.user", "limit must not be negative")

			if got := dbMeta.Tables[0].SelectPermissions; len(got) != 2 {
				t.Errorf("reconcile mutated the input permissions: %+v", got)
			}
		})
	}
}
