package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/ai/autoai/embeddings"
	"github.com/nhost/nhost/services/ai/knowledge/index/mock"
	"go.uber.org/mock/gomock"
)

func autoResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

func TestKnowledgeEmbeddingKeys(t *testing.T) {
	t.Parallel()

	const injected = `x"}) { private } #`

	tests := []struct{ typ, id, variable string }{
		{"String", injected, `"x\"}) { private } #"`},
		{"Int", "-2147483648", "-2147483648"},
		{"bigint", "9007199254740993", "9007199254740993"},
		{"uuid", "10000000-0000-0000-0000-000000000001", `"10000000-0000-0000-0000-000000000001"`},
		{"Int", "2147483648", ""},
		{"Int", "01", ""},
		{"bigint", "1e3", ""},
		{"uuid", injected, ""},
		{"String", strings.Repeat("a", 513), ""},
		{"Boolean", "true", ""},
	}
	for _, tt := range tests {
		t.Run(tt.typ+"/"+tt.id[:min(12, len(tt.id))], func(t *testing.T) {
			t.Parallel()

			item := row{Root: "movies", KeyType: tt.typ, ID: tt.id, Content: "text"}

			ref := item.cite(autoEmbeddings, 0, 4).Ref
			if ref.valid() != (tt.variable != "") {
				t.Fatal("wrong key validation")
			}

			if tt.variable == "" {
				return
			}

			calls := 0
			s := Service{
				client: &graphqlClient{
					endpoint: "http://hasura",
					http: doFunc(func(r *http.Request) (*http.Response, error) {
						calls++

						var req struct {
							Query     string
							Variables struct {
								Where map[string]map[string]json.RawMessage
							}
						}
						if json.NewDecoder(r.Body).Decode(&req) != nil ||
							strings.Contains(req.Query, "private") ||
							strings.Contains(req.Query, "feature") ||
							string(req.Variables.Where["code"]["_eq"]) != tt.variable {
							t.Fatal("unsafe or untyped key variable")
						}

						id := tt.variable
						if tt.typ == "bigint" {
							id = strconv.Quote(tt.id)
						}

						return autoResponse(
							`{"data":{"rows":[{"code":` + id + `,"title":"text"}]}}`,
						), nil
					}),
				},
			}
			caps := capabilities{
				auto: []autoSource{
					{
						object:  "Film",
						list:    "movies",
						key:     "code",
						keyType: tt.typ,
						inputs:  []embeddings.Input{{Name: "title", Scalar: "String"}},
						vector:  &autoVector{column: "feature"},
					},
				},
			}

			got, err := s.readAuto(t.Context(), nil, &caps, readRequest{Ref: ref, Limit: 4})
			if err != nil || got.Ref != ref || got.Content != "text" || calls != 1 {
				t.Fatalf("typed lookup: %v", err)
			}
		})
	}
}

func TestKnowledgeEmbeddingFanout(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)

	var (
		caps capabilities
		s    Service
	)

	s.providers = make(map[string]embeddings.EmbeddingsGenerator)
	// Duplicate projection on the first table must share a single page and
	// embedding; table four falls back to text and table five isn't opened.
	for i := range 5 {
		name := "table" + strconv.Itoa(i)

		provider := mock.NewMockgenerator(ctrl)
		if i < 3 {
			provider.EXPECT().
				EmbeddingsGenerate(gomock.Any(), "refund", "model", new(int64(2))).
				Return([]float64{1, 0}, nil)
		}

		s.providers[name] = provider
		src := autoSource{
			object:  name,
			list:    name,
			key:     "id",
			keyType: "Int",
			inputs:  []embeddings.Input{{Name: "title", Alias: "private", Scalar: "String"}},
			vector: &autoVector{
				column:     "feature",
				provider:   name,
				model:      "model",
				dimensions: new(int64(2)),
			},
		}

		caps.auto = append(caps.auto, src)
		if i == 0 {
			src.vector = &autoVector{
				column:     "second",
				provider:   name,
				model:      "model",
				dimensions: new(int64(2)),
			}
			caps.auto = append(caps.auto, src)
		}
	}

	calls := 0
	s.client = &graphqlClient{
		endpoint: "http://hasura",
		http: doFunc(func(r *http.Request) (*http.Response, error) {
			calls++

			body, err := io.ReadAll(r.Body)
			if err != nil || strings.Contains(string(body), "table4") ||
				strings.Contains(string(body), "private") {
				t.Fatal("excessive or unsafe fanout")
			}

			if strings.Contains(string(body), `"_gt":1`) {
				return autoResponse(`{"data":{"rows":[]}}`), nil
			}

			return autoResponse(
				`{"data":{"rows":[{"id":1,"title":"refund","feature":"[1,0]","second":[1,0]}]}}`,
			), nil
		}),
	}
	q := searchRequest{Query: "refund", Sources: []string{autoEmbeddings}, Limit: 10}

	got, err := merge(s.rankAuto(t.Context(), nil, &caps, q, s.managed.Query(q.Query)), q.Limit)
	if err != nil || !got.Partial || len(got.Results) != 4 || calls != 8 {
		t.Fatalf("fanout or deduplication: %v, %d calls", err, calls)
	}

	for i, r := range got.Results {
		if r.Ref.Root != "table"+strconv.Itoa(i) || r.Excerpt != "refund" {
			t.Fatal("unstable or duplicate result")
		}
	}
}

func TestKnowledgeEmbeddingLimits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                     string
		padding, pageSize, calls int
	}{
		{"row limit", 0, 64, 16}, {"Hasura limit", 0, 1, 32}, {"transfer limit", 6 << 20, 64, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			calls, sent, filtered := 0, 0, 0
			s := Service{
				client: &graphqlClient{
					endpoint: "http://hasura",
					http: doFunc(func(r *http.Request) (*http.Response, error) {
						calls++

						var req struct {
							Variables struct {
								Limit int
								Where struct {
									Or []map[string]map[string]string `json:"_or"`
									ID struct {
										After int   `json:"_gt"`
										Skip  []int `json:"_nin"`
									}
								}
							}
						}
						if json.NewDecoder(r.Body).Decode(&req) != nil ||
							req.Variables.Limit != min(64, 1000-sent) {
							t.Fatal("incorrect page limit")
						}

						where := req.Variables.Where
						if calls <= 4 && sent < 128 {
							if len(where.Or) != 1 || where.Or[0]["title"]["_ilike"] != "%x%" ||
								where.ID.After != sent {
								t.Fatal("incorrect keyword predicate or cursor")
							}

							filtered += tt.pageSize
						} else {
							after := sent
							if sent == filtered {
								after = 0
							}

							if where.Or != nil || len(where.ID.Skip) != filtered ||
								where.ID.After != after {
								t.Fatal("incorrect ordered cursor or key exclusions")
							}
						}

						var rows []string
						for range min(tt.pageSize, req.Variables.Limit) {
							sent++
							rows = append(rows, fmt.Sprintf(`{"id":%d,"title":"x"}`, sent))
						}

						// Transfer includes the whole envelope, not just projected fields.
						padding := strings.Repeat("x", tt.padding)

						return autoResponse(
							`{"data":{"rows":[` + strings.Join(
								rows,
								",",
							) + `]},"extensions":{"padding":"` + padding + `"}}`,
						), nil
					}),
				},
			}
			caps := capabilities{
				auto: []autoSource{
					{
						object:      "Film",
						list:        "movies",
						key:         "id",
						keyType:     "Int",
						inputs:      []embeddings.Input{{Name: "title", Scalar: "String"}},
						ilike:       []string{"title"},
						excludeKeys: true,
					},
				},
			}
			q := searchRequest{Query: "x", Sources: []string{autoEmbeddings}, Limit: 3}

			got, err := merge(
				s.rankAuto(t.Context(), nil, &caps, q, s.managed.Query(q.Query)),
				q.Limit,
			)
			if err != nil || !got.Partial || len(got.Results) != 3 || calls != tt.calls {
				t.Fatalf("expected bounded scan, got %d calls: %v", calls, err)
			}
		})
	}
}

func TestKnowledgeEmbeddingPrefilter(t *testing.T) {
	t.Parallel()

	const rows = `{"id":1,"title":"refund","code":"US"},{"id":2,"title":null,"code":"YY"}`

	tests := []struct {
		name, query                       string
		failFilter, failScan, credentials bool
		want                              int
	}{
		{"overlap and masked false positive", "refund", false, false, false, 2},
		{"crosses fields", "refund\nUS", false, false, false, 1},
		{"slow prefilter", "refund", true, false, false, 2},
		{"ordered scan outage", "refund", false, true, false, 1},
		{"rejected credentials", "refund", false, false, true, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var (
				s                 Service
				filtered, ordered bool
			)

			s.client = &graphqlClient{
				endpoint: "http://hasura",
				http: doFunc(func(r *http.Request) (*http.Response, error) {
					body, err := io.ReadAll(r.Body)
					if err != nil || strings.Contains(string(body), `"code":`) ||
						strings.Contains(string(body), `"_nin"`) {
						t.Fatal("unsupported filter")
					}

					if strings.Contains(string(body), `"_gt"`) {
						return autoResponse(`{"data":{"rows":[]}}`), nil
					}

					if strings.Contains(string(body), `"_ilike"`) {
						filtered = true

						switch {
						case tt.credentials:
							return autoResponse(
								`{"errors":[{"extensions":{"code":"invalid-jwt"}}]}`,
							), nil
						case tt.failFilter:
							return nil, context.DeadlineExceeded
						case tt.query != "refund":
							return autoResponse(`{"data":{"rows":[]}}`), nil
						default:
							return autoResponse(`{"data":{"rows":[` + rows + `]}}`), nil
						}
					}

					ordered = true

					if tt.failScan {
						return nil, io.ErrUnexpectedEOF
					}

					return autoResponse(
						`{"data":{"rows":[` + rows + `,{"id":3,"title":"other","code":"refund"}]}}`,
					), nil
				}),
			}
			caps := capabilities{auto: []autoSource{
				{
					object:  "Film",
					list:    "movies",
					key:     "id",
					keyType: "Int",
					inputs: []embeddings.Input{
						{Name: "title", Scalar: "String"},
						{Name: "code", Scalar: "bpchar"},
					},
					ilike: []string{"title"},
				},
			}}
			q := searchRequest{Query: tt.query, Sources: []string{autoEmbeddings}, Limit: 2}

			got, err := merge(
				s.rankAuto(t.Context(), nil, &caps, q, s.managed.Query(q.Query)),
				q.Limit,
			)
			if !filtered || ordered == tt.credentials {
				t.Fatal("wrong passes attempted")
			}

			if tt.credentials {
				if !errors.Is(err, errCredentials) {
					t.Fatal("credentials failure ignored")
				}

				return
			}

			if err != nil || got.Partial != (tt.failFilter || tt.failScan) ||
				len(got.Results) != tt.want ||
				got.Results[0].Ref.ID != "1" ||
				(tt.want == 2 && got.Results[1].Ref.ID != "3") {
				t.Fatalf("unexpected result: %+v, %v", got, err)
			}
		})
	}
}

func TestKnowledgeEmbeddingBigint(t *testing.T) {
	t.Parallel()

	table := autoTable{key: "id", keyType: "bigint", text: []string{"title"}}

	tests := []struct {
		raw, id string
		score   bool
	}{
		{`9007199254740991`, "9007199254740991", true},
		{`9007199254740992`, "9007199254740992", false},
		{`-9007199254740993`, "-9007199254740993", false},
		{`"9007199254740993"`, "9007199254740993", true},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()

			values := autoRow{"id": json.RawMessage(tt.raw), "title": json.RawMessage(`"refund"`)}

			item, err := table.item(values)
			if err != nil || item.ID != tt.id || item.Content != "refund" ||
				table.compatibleKey(values) != tt.score {
				t.Fatal("wrong key or score eligibility")
			}
		})
	}
}
