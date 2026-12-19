package knowledge_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nhost/nhost/services/ai/knowledge"
	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/mock"
	"go.uber.org/mock/gomock"
)

func storageSchema(role string) map[string]any {
	type obj = map[string]any

	data := discoveryData()
	field := func(name, kind, typ string) obj {
		base := obj{"kind": kind, "name": strings.TrimPrefix(typ, "[]")}
		if strings.HasPrefix(typ, "[]") {
			base = obj{"kind": "LIST", "ofType": base}
		}

		return obj{"name": name, "type": base}
	}
	one := field("file", "OBJECT", "files")
	one["args"] = []obj{field("id", "SCALAR", "uuid")}
	list := field("files", "OBJECT", "[]files")
	list["args"] = []obj{
		field("limit", "SCALAR", "Int"),
		field("where", "INPUT_OBJECT", "files_bool_exp"),
		field("order_by", "INPUT_OBJECT", "[]files_order_by"),
	}

	roots := []obj{one, list}
	switch role {
	case "no-download":
		roots = roots[1:]
	case "read-only":
		roots = roots[:1]
	}

	data["__schema"] = obj{"queryType": obj{"fields": roots}}

	var columns []obj
	for name, scalar := range map[string]string{
		"id": "uuid", "name": "String", "size": "Int", "bucketId": "String", "etag": "String",
		"mimeType": "String", "uploadedByUserId": "uuid", "isUploaded": "Boolean",
		"createdAt": "timestamptz", "updatedAt": "timestamptz", "metadata": "jsonb",
	} {
		if role != "missing-field" || name != "metadata" {
			columns = append(columns, field(name, "SCALAR", scalar))
		}
	}

	filter := []obj{
		field("id", "INPUT_OBJECT", "uuid_comparison_exp"),
		field("isUploaded", "INPUT_OBJECT", "Boolean_comparison_exp"),
	}
	if role != "no-mime" {
		filter = append(filter, field("mimeType", "INPUT_OBJECT", "String_comparison_exp"))
	}

	if role != "prefix" {
		data["text"] = obj{"inputFields": []obj{
			field("_ilike", "SCALAR", "String"), field("_iregex", "SCALAR", "String"),
		}}
	}

	data["files"] = obj{"fields": columns}
	data["fileFilter"] = obj{"inputFields": filter}
	data["fileOrder"] = obj{"inputFields": []obj{field("id", "ENUM", "order_by")}}
	data["boolean"] = obj{"inputFields": []obj{field("_eq", "SCALAR", "Boolean")}}

	return data
}

func checkMIMEFilter(t *testing.T, role string, filter map[string]string) {
	t.Helper()

	switch role {
	case "no-mime":
		if filter != nil {
			t.Error("used unavailable MIME filter")
		}
	case "prefix":
		if len(filter) != 1 || filter["_ilike"] != "text/%" {
			t.Error("missing case-insensitive MIME prefix")
		}
	default:
		types, err := regexp.Compile("(?i)" + filter["_iregex"])
		if err != nil || len(filter) != 1 || !types.MatchString("Text/PLAIN;charset=utf-8") ||
			!types.MatchString(
				"TEXT/markdown;   Charset=UTF-8",
			) || !types.MatchString("text/plain") ||
			!types.MatchString(
				"text/markdown",
			) || types.MatchString("text/html") || types.MatchString("image/png") {
			t.Error("incorrect MIME filter")
		}
	}
}

func storageID(n int) string {
	return fmt.Sprintf("10000000-0000-0000-0000-%012d", n)
}

func storageServer(t *testing.T) *knowledge.Service {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := r.Header.Get("X-Hasura-Role")

		var req struct {
			Query string `json:"query"`
			Vars  struct {
				Limit int `json:"limit"`
				Where struct {
					ID   map[string]string `json:"id"`
					MIME map[string]string `json:"mimeType"`
				} `json:"where"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}

		var data any

		v := index.FileVersion{
			ID:       docID,
			Updated:  time.Now(),
			Size:     6,
			MIME:     "text/plain",
			ETag:     `"12345678901234567890123456789012"`,
			Uploaded: true,
		}
		switch {
		case strings.Contains(req.Query, "__schema"):
			if strings.Contains(req.Query, "files_bool_exp") == (role == "disabled") {
				t.Error("incorrect file discovery scope")
			}

			data = storageSchema(role)
		case strings.Contains(req.Query, "KnowledgeFiles"):
			checkMIMEFilter(t, role, req.Vars.Where.MIME)

			count := 1
			switch role {
			case "masked":
				v.ETag = ""
			case "prefix":
				count = 2
			case "big":
				v.Size, count = 1<<20, 9
			case "seventeenth":
				v.MIME, count = "TEXT/markdown;   Charset=UTF-8", 17
			case "limit":
				count = 129
			}

			rows := []index.FileVersion{}
			for i := 1; i <= count && len(rows) < req.Vars.Limit; i++ {
				v.ID = storageID(i)
				if role == "prefix" && i == 2 {
					v.MIME = "text/html" // The broader prefilter alone must not trigger a download.
				}

				if v.ID > req.Vars.Where.ID["_gt"] {
					rows = append(rows, v)
				}
			}

			data = map[string]any{"files": rows}
		default:
			data = map[string]any{"file": v}
		}

		if err := json.NewEncoder(w).Encode(map[string]any{"data": data}); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	s, err := knowledge.NewService(server.URL, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func TestKnowledgeStorageHTTP(t *testing.T) {
	t.Parallel()

	tests := []struct {
		role          string
		search, read  bool
		calls, status int
		partial       bool
		match         int
	}{
		{"disabled", false, false, 0, 200, false, 0},
		{"no-download", false, false, 0, 200, false, 0},
		{"missing-field", false, false, 0, 200, false, 0},
		{"read-only", false, true, 0, 200, false, 0},
		{"masked", true, true, 0, 200, false, 0},
		{"denied", true, true, 1, 200, false, 0},
		{"pending", true, true, 1, 200, true, 0},
		{"no-mime", true, true, 1, 200, false, 1},
		{"prefix", true, true, 1, 200, false, 1},
		{"seventeenth", true, true, 17, 200, false, 17},
		{"limit", true, true, 128, 200, true, 128},
		{"big", true, true, 8, 200, true, 8},
		{"outage", true, true, 1, 503, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.role, func(t *testing.T) {
			t.Parallel()
			s := storageServer(t)

			reader := mock.NewMockfileReader(gomock.NewController(t))
			if tt.role != "disabled" {
				s.SetFileReader(reader)
			}

			ops, err := s.Operations(t.Context(), http.Header{"X-Hasura-Role": {tt.role}}, "")
			if err != nil || (ops.Search != nil) != tt.search || (ops.Read != nil) != tt.read {
				t.Fatal("incorrect Storage capabilities")
			}

			reader.EXPECT().
				Read(gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(func(ctx context.Context, h http.Header, v index.FileVersion) (string, error) {
					if _, ok := ctx.Deadline(); !ok || h.Get("X-Hasura-Role") != tt.role {
						t.Error("missing deadline or caller")
					}

					switch tt.role {
					case "pending":
						return "", index.ErrFilePending
					case "denied":
						return "", nil
					case "outage":
						return "", io.ErrUnexpectedEOF
					}

					if v.ID == storageID(tt.match) {
						return "refund", nil
					}

					return "others", nil
				}).
				Times(tt.calls)

			body := call(
				t,
				s,
				"search",
				tt.role,
				`{"query":"refund","source_types":["storage"]}`,
				tt.status,
			)
			if tt.status == 200 &&
				(!strings.Contains(body, fmt.Sprintf(`"partial":%t`, tt.partial)) ||
					strings.Contains(body, `"excerpt"`) != (tt.match > 0) ||
					tt.match > 0 && !strings.Contains(body, storageID(tt.match))) {
				t.Fatal("wrong coverage or unauthorized result")
			}

			if tt.role == "read-only" {
				reader.EXPECT().Read(gomock.Any(), gomock.Any(), gomock.Any()).Return("refund", nil)

				fileRef := strings.Replace(ref(strings.Repeat("a", 64)), "document", "storage", 1)

				got := call(t, s, "read", tt.role, `{"ref":`+fileRef+`,"byte_offset":123}`, 200)
				if !strings.Contains(got, `"changed":true`) ||
					!strings.Contains(got, `"content":"refund"`) {
					t.Fatal("wrong file window")
				}
			}
		})
	}
}
