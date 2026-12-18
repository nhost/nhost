package hasura_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/hasura"
)

func TestAutoEmbeddingSources(t *testing.T) {
	t.Parallel()

	const (
		row = `{"table":{"schema":"catalog","name":"items"},"key":"item_id","vector":"embedding",
"columns":{"item_id":"int4","title":"varchar","embedding":"vector","outdated":"bool",
"code":"bpchar","rating":"float8","weight":"float4","quantity":"int2","category":"citext"},
"provider":"private-provider","model":"model","dimensions":256,"query":"private-query","mutation":"private-mutation"}`
		custom = `{"custom_name":"Product","custom_root_fields":{"select":{"name":"products"},
"update_by_pk":"changeProduct"},"column_config":{"item_id":{"custom_name":"productID"}},
"custom_column_names":{"embedding":"features"}}`
	)

	base := hasura.EmbeddingSource{
		Object:     "catalog_items",
		List:       "catalog_items",
		UpdateByPK: "update_catalog_items_by_pk",
		Update:     "update_catalog_items",
		Key:        "item_id",
		Vector:     "embedding",
		Outdated:   "outdated",
		Provider:   "private-provider",
		Model:      "model",
		Dimensions: new(int64(256)),
		Columns: map[string]string{
			"item_id":   "Int",
			"title":     "String",
			"embedding": "vector",
			"outdated":  "Boolean",
			"code":      "bpchar",
			"rating":    "float8",
			"weight":    "Float",
			"quantity":  "smallint",
			"category":  "citext",
		},
		Query:    "private-query",
		Mutation: "private-mutation",
	}
	product := base
	product.List, product.Object, product.Key, product.Vector = "products", "Product", "productID", "features"
	product.UpdateByPK, product.Update = "changeProduct", "update_Product"
	product.Columns = maps.Clone(base.Columns)
	delete(product.Columns, "item_id")
	delete(product.Columns, "embedding")
	product.Columns["productID"] = "Int"
	product.Columns["features"] = "vector"

	tests := []struct {
		name, config, table string
		want                []hasura.EmbeddingSource
		fail                bool
	}{
		{"non-public defaults", `{}`, "items", []hasura.EmbeddingSource{base}, false},
		{"custom roots and columns", custom, "items", []hasura.EmbeddingSource{product}, false},
		{"not tracked here", `{}`, "other", nil, false},
		{"collision", `{"custom_column_names":{"embedding":"title"}}`, "items", nil, false},
		{
			"conflict",
			`{"custom_column_names":{"title":"a"},"column_config":{"title":{"custom_name":"b"}}}`,
			"items",
			nil,
			false,
		},
		{"metadata failure", `{}`, "items", nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := newMetadataTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v2/query":
					var req hasura.SQLRequest
					if json.NewDecoder(r.Body).Decode(&req) != nil || req.Type != "run_sql" ||
						!req.Args.ReadOnly || req.Args.Source != "default" || strings.Contains(req.Args.SQL, "private-") {
						t.Error("expected static read-only inventory on default")
					}

					if err := json.NewEncoder(w).Encode(hasura.RunSQLResponse{
						ResultType: "TuplesOk", Result: [][]any{{"configuration"}, {row}},
					}); err != nil {
						t.Error(err)
					}
				case "/v1/metadata":
					if tt.fail {
						http.Error(w, `{"error":"private-response"}`, http.StatusBadRequest)
						return
					}

					body := `{"sources":[{"name":"other","kind":"postgres","tables":[{"table":{"schema":"catalog","name":"items"}}]},
{"name":"default","kind":"postgres","tables":[{"table":{"schema":"catalog","name":"` + tt.table + `"},"configuration":` + tt.config + `}]}]}`
					if _, err := w.Write([]byte(body)); err != nil {
						t.Error(err)
					}
				default:
					t.Error("unexpected request")
				}
			})

			got, err := client.AutoEmbeddingSources(t.Context(), "default")
			if (err != nil) != tt.fail || err != nil && strings.Contains(err.Error(), "private-") {
				t.Fatal("unexpected inventory error or leaked response")
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("sources (-want +got):\n%s", diff)
			}
		})
	}
}
