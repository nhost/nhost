package migrations_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nhost/nhost/services/auth/go/migrations"
)

func TestApplyHasuraMetadataPreservesGrantRelationships(t *testing.T) {
	t.Parallel()
	// Retain the API's raw relationship shape, including project-owned manual relationships.
	tables := map[string]map[string]any{
		"oauth2_grants": {
			"table":         map[string]string{"schema": "auth", "name": "oauth2_grants"},
			"configuration": map[string]any{},
			"array_relationships": []any{map[string]any{
				"name": "items", "using": map[string]any{"manual_configuration": map[string]any{
					"remote_table":   map[string]string{"schema": "public", "name": "grant_items"},
					"column_mapping": map[string]string{"id": "grant_id"},
				}},
			}},
			"object_relationships": []any{
				map[string]any{
					"name": "projectOwner",
					"using": map[string]any{"manual_configuration": map[string]any{
						"remote_table":   map[string]string{"schema": "public", "name": "owners"},
						"column_mapping": map[string]string{"user_id": "id"},
					}},
				},
			},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveHasuraTestMetadata(t, tables, w, r)
	}))
	defer server.Close()

	for range 2 {
		if err := migrations.ApplyHasuraMetadata(
			t.Context(),
			server.URL,
			"",
			slog.New(slog.DiscardHandler),
		); err != nil {
			t.Fatal(err)
		}
	}

	encoded, err := json.Marshal(tables)
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]struct {
		Configuration struct {
			CustomName       string `json:"custom_name"`
			CustomRootFields struct {
				SelectByPK string `json:"select_by_pk"`
			} `json:"custom_root_fields"`
			CustomColumnNames map[string]string `json:"custom_column_names"`
		} `json:"configuration"`
		ObjectRelationships []struct {
			Name string `json:"name"`
		} `json:"object_relationships"`
		ArrayRelationships []struct {
			Name string `json:"name"`
		} `json:"array_relationships"`
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}

	grants := got["oauth2_grants"]
	if grants.Configuration.CustomName != "authOauth2Grants" ||
		grants.Configuration.CustomRootFields.SelectByPK != "authOauth2Grant" {
		t.Fatalf("unexpected grant names: %+v", grants.Configuration)
	}

	if len(grants.ObjectRelationships) != 3 || len(grants.ArrayRelationships) != 3 {
		t.Fatalf("grant relationships were lost or duplicated: %+v", grants)
	}

	for _, table := range []string{"oauth2_auth_requests", "oauth2_refresh_tokens"} {
		if got[table].Configuration.CustomColumnNames["grant_id"] != "grantId" {
			t.Errorf("%s grant column was not customized", table)
		}

		found := false
		for _, relationship := range got[table].ObjectRelationships {
			if relationship.Name == "grant" {
				found = true
			}
		}

		if !found {
			t.Errorf("%s has no grant relationship", table)
		}
	}
}

func serveHasuraTestMetadata(
	t *testing.T,
	tables map[string]map[string]any,
	w http.ResponseWriter,
	r *http.Request,
) {
	t.Helper()

	var request struct {
		Type string                     `json:"type"`
		Args map[string]json.RawMessage `json:"args"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Errorf("decoding metadata request: %v", err)
		w.WriteHeader(http.StatusBadRequest)

		return
	}

	respond := func(value any) {
		t.Helper()

		if err := json.NewEncoder(w).Encode(value); err != nil {
			t.Errorf("encoding metadata response: %v", err)
		}
	}
	if request.Type == "export_metadata" {
		all := make([]any, 0, len(tables))
		for _, table := range tables {
			all = append(all, table)
		}

		respond(map[string]any{"metadata": map[string]any{"sources": []any{
			map[string]any{"name": "default", "tables": all},
		}}})

		return
	}

	var table struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(request.Args["table"], &table); err != nil {
		t.Errorf("decoding table: %v", err)
		w.WriteHeader(http.StatusBadRequest)

		return
	}

	switch request.Type {
	case "pg_track_table":
		if _, exists := tables[table.Name]; exists {
			w.WriteHeader(http.StatusBadRequest)
			respond(
				map[string]string{
					"code":  "already-tracked",
					"error": "table is already tracked",
				},
			)

			return
		}

		tables[table.Name] = map[string]any{
			"table":         request.Args["table"],
			"configuration": request.Args["configuration"],
		}
	case "pg_set_table_customization":
		tables[table.Name]["configuration"] = request.Args["configuration"]
	case "pg_create_array_relationship", "pg_create_object_relationship":
		key := "array_relationships"
		if request.Type == "pg_create_object_relationship" {
			key = "object_relationships"
		}

		relationships, _ := tables[table.Name][key].([]any)
		tables[table.Name][key] = append(relationships, map[string]any{
			"name":  request.Args["name"],
			"using": request.Args["using"],
		})
	default:
		t.Errorf("unexpected metadata operation: %s", request.Type)
		w.WriteHeader(http.StatusBadRequest)

		return
	}

	respond(map[string]string{"message": "success"})
}
