package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/nhost/nhost/services/ai/autoai/embeddings"
	"github.com/nhost/nhost/services/ai/knowledge/index"
)

const (
	document         = "document"
	memory           = "memory"
	autoEmbeddings   = "auto_embeddings"
	storage          = "storage"
	discoveryTimeout = 2 * time.Second
)

// Service uses a separate, caller-only GraphQL client. Neither the schema nor
// the credentials used for any operation are cached on the service.
type Service struct {
	client    *graphqlClient
	tables    map[string]table
	managed   *index.Index
	files     fileReader
	auto      autoCatalog
	providers map[string]embeddings.EmbeddingsGenerator
}

type table struct {
	list string
	one  string
}

// NewService configures Knowledge retrieval at the operator's Hasura URL.
// Pass the worker registry (even if empty) when running inventory discovery.
// A nil registry starts in native-only mode.
func NewService(
	graphqlURL string,
	managed *index.Index,
	providers map[string]embeddings.EmbeddingsGenerator,
) (*Service, error) {
	client, err := newGraphQLClient(graphqlURL)
	if err != nil {
		return nil, fmt.Errorf("configuring Knowledge: %w", err)
	}

	var service Service

	service.client, service.managed = client, managed
	service.auto.changed = make(chan struct{}, 1)

	service.providers = providers
	if providers == nil {
		service.auto.current.Store(&autoSnapshot{ready: true, sources: nil})
	}

	service.tables = map[string]table{
		document: {list: "aiKnowledgeDocuments", one: "aiKnowledgeDocument"},
		memory:   {list: "aiKnowledgeMemories", one: "aiKnowledgeMemory"},
	}

	return &service, nil
}

// Only ask for root signatures and specific native types. Listing every type,
// description and relationship in a project's schema can be prohibitively large.
const discoveryQuery = `query KnowledgeSchema {
  __schema {
    queryType { ...Roots }
    mutationType { ...Roots }
  }
  key: __type(name:"uuid_comparison_exp") { ...Inputs }
  text: __type(name:"String_comparison_exp") { ...Inputs }
  version: __type(name:"bigint_comparison_exp") { ...Inputs }
  boolean: __type(name:"Boolean_comparison_exp") { ...Inputs }
  direction: __type(name:"order_by") { enumValues { name } }
  documents: __type(name:%q) { ...Columns }
  docFilter: __type(name:%q) { ...Inputs }
  docOrder: __type(name:%q) { ...Inputs }
  memories: __type(name:%q) { ...Columns }
  memFilter: __type(name:%q) { ...Inputs }
  memOrder: __type(name:%q) { ...Inputs }
  insert: __type(name:%q) { ...Inputs }
  set: __type(name:%q) { ...Inputs }
  result: __type(name:%q) { ...Columns }%s
}
fragment Roots on __Type { fields { name type { ...Ref } args { name type { ...Ref } } } }
` + fieldFragments

const fieldFragments = `fragment Columns on __Type { fields { name type { ...Ref } } }
fragment Inputs on __Type { inputFields { name type { ...Ref } } }
fragment Ref on __Type { kind name ofType { kind name ofType { kind name ofType { kind name } } } }`

type typeRef struct {
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	OfType *typeRef `json:"ofType"`
}

// Strip nullability but preserve list shape: inherited roles can make even
// normally required columns nullable through conditional redaction.
func (r typeRef) matches(name, kind string) bool {
	if r.Kind == "NON_NULL" && r.OfType != nil {
		return r.OfType.matches(name, kind)
	}

	if r.Kind == "LIST" && r.OfType != nil && strings.HasPrefix(name, "[]") {
		return r.OfType.matches(name[2:], kind)
	}

	return r.Name == name && r.Kind == kind
}

type field struct {
	Name string  `json:"name"`
	Type typeRef `json:"type"`
	Args fields  `json:"args"`
}

type fields []field

func (fs fields) get(name string) field {
	for _, f := range fs {
		if f.Name == name {
			return f
		}
	}

	var absent field

	return absent
}

func (fs fields) scalar(name, scalar string) bool {
	return fs.get(name).Type.matches(scalar, "SCALAR")
}

type schemaType struct {
	Fields fields `json:"fields"`
	Inputs fields `json:"inputFields"`
	Values fields `json:"enumValues"`
}

type schema struct {
	Roots struct {
		Query    schemaType `json:"queryType"`
		Mutation schemaType `json:"mutationType"`
	} `json:"__schema"`
	Key        schemaType `json:"key"`
	Text       schemaType `json:"text"`
	Version    schemaType `json:"version"`
	Boolean    schemaType `json:"boolean"`
	Direction  schemaType `json:"direction"`
	Documents  schemaType `json:"documents"`
	DocFilter  schemaType `json:"docFilter"`
	DocOrder   schemaType `json:"docOrder"`
	Memories   schemaType `json:"memories"`
	MemFilter  schemaType `json:"memFilter"`
	MemOrder   schemaType `json:"memOrder"`
	Insert     schemaType `json:"insert"`
	Set        schemaType `json:"set"`
	Result     schemaType `json:"result"`
	Files      schemaType `json:"files"`
	FileFilter schemaType `json:"fileFilter"`
	FileOrder  schemaType `json:"fileOrder"`
}

type access struct {
	table                                   table
	byPK, byFilter, search, semantic, batch bool
	title, created, updated                 bool
	mimeFilter                              map[string]string
}

type capabilities struct {
	sources  map[string]access
	auto     []autoSource
	autoErr  error
	catalog  *autoSnapshot
	pinOrder string
	// Only usable mutation roots retain their caller-visible input fields.
	insert, update fields
	delete         bool
}

func (s *Service) discover(
	ctx context.Context,
	headers http.Header,
	sources ...string,
) (*capabilities, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()

	fileTypes := ""
	if s.files != nil && slices.Contains(sources, storage) {
		fileTypes = storageTypes
	}

	docs, mem := s.tables[document], s.tables[memory]
	query := fmt.Sprintf(discoveryQuery,
		docs.list, docs.list+"_bool_exp", docs.list+"_order_by",
		mem.list, mem.list+"_bool_exp", mem.list+"_order_by",
		mem.list+"_insert_input", mem.list+"_set_input", mem.list+"_mutation_response", fileTypes,
	)

	data, err := s.client.execute(ctx, headers, query, nil)
	if err != nil {
		return nil, err
	}

	var sc schema
	if json.Unmarshal(data, &sc) != nil || !sc.complete(docs, mem) || ctx.Err() != nil {
		return nil, errGraphQLUnavailable
	}

	var caps capabilities

	caps.sources = map[string]access{
		document: sc.access(docs, sc.Documents.Fields, sc.DocFilter.Inputs, sc.DocOrder.Inputs),
		memory:   sc.access(mem, sc.Memories.Fields, sc.MemFilter.Inputs, sc.MemOrder.Inputs),
	}
	caps.pinOrder = sc.pinOrder(mem)
	sc.memoryMutations(mem, &caps)

	if fileTypes != "" {
		caps.sources[storage], err = sc.fileAccess()
		if err != nil {
			return nil, err
		}
	}

	if !slices.Contains(sources, autoEmbeddings) {
		return &caps, nil
	}

	caps.catalog = s.auto.current.Load()

	caps.auto, caps.autoErr = s.discoverAuto(ctx, headers, &sc)
	if errors.Is(caps.autoErr, errCredentials) {
		return nil, errCredentials
	}

	return &caps, nil
}

// A role may legitimately have no native roots. But if a root is present,
// missing introspection for its declared types isn't an empty permission set.
func (sc *schema) complete(docs, mem table) bool {
	roots := sc.Roots.Query.Fields
	if len(roots) == 0 {
		return false
	}

	available := func(t table, columns, filter, order schemaType) bool {
		list := roots.get(t.list)
		if list.Name == "" && roots.get(t.one).Name == "" {
			return true
		}

		return len(columns.Fields) != 0 &&
			(list.Args.get("where").Name == "" || filter.Inputs != nil) &&
			(list.Args.get("order_by").Name == "" || order.Inputs != nil)
	}

	return available(docs, sc.Documents, sc.DocFilter, sc.DocOrder) &&
		available(mem, sc.Memories, sc.MemFilter, sc.MemOrder)
}

func (sc *schema) idFilter(filter fields) bool {
	return filter.get("id").Type.matches("uuid_comparison_exp", "INPUT_OBJECT") &&
		sc.Key.Inputs.scalar("_eq", "uuid")
}

func (t table) listable(list field) bool {
	return list.Type.matches("[]"+t.list, "OBJECT") && list.Args.scalar("limit", "Int") &&
		list.Args.get("where").Type.matches(t.list+"_bool_exp", "INPUT_OBJECT")
}

func (sc *schema) idOrder(t table, list field, order fields) bool {
	return list.Args.get("order_by").Type.matches("[]"+t.list+"_order_by", "INPUT_OBJECT") &&
		order.get("id").Type.matches("order_by", "ENUM") &&
		sc.Direction.Values.get("asc").Name != "" && sc.Key.Inputs.scalar("_gt", "uuid")
}

func (sc *schema) access(t table, columns, filter, order fields) access {
	list := sc.Roots.Query.Fields.get(t.list)
	one := sc.Roots.Query.Fields.get(t.one)
	readable := columns.scalar("id", "uuid") && columns.scalar("content", "String")
	byFilter := readable && t.listable(list) && sc.idFilter(filter)
	pageable := byFilter && sc.idOrder(t, list, order) &&
		filter.get("content").Type.matches("String_comparison_exp", "INPUT_OBJECT")

	return access{
		table:    t,
		byPK:     readable && one.Type.matches(t.list, "OBJECT") && one.Args.scalar("id", "uuid"),
		byFilter: byFilter,
		batch:    byFilter && sc.Key.Inputs.get("_in").Type.matches("[]uuid", "SCALAR"),
		search:   pageable && sc.Text.Inputs.scalar("_ilike", "String"),
		semantic: pageable && columns.scalar("contentVersion", "bigint") &&
			filter.get("contentVersion").Type.matches("bigint_comparison_exp", "INPUT_OBJECT") &&
			sc.Text.Inputs.scalar("_is_null", "Boolean") &&
			sc.Version.Inputs.scalar("_is_null", "Boolean"),
		title:      columns.scalar("title", "String"),
		created:    columns.scalar("createdAt", "timestamptz"),
		updated:    columns.scalar("updatedAt", "timestamptz"),
		mimeFilter: nil,
	}
}

func (t table) mutation(verb string) string {
	return verb + strings.ToUpper(t.list[:1]) + t.list[1:]
}

func (sc *schema) memoryMutations(t table, caps *capabilities) {
	if !sc.Result.Fields.scalar("affected_rows", "Int") {
		return
	}

	// Bulk mutations support affected_rows even for insert-only roles. A type
	// being present in isolation is not evidence that a root is callable.
	args := func(verb string) fields {
		root := sc.Roots.Mutation.Fields.get(t.mutation(verb))
		if !root.Type.matches(t.list+"_mutation_response", "OBJECT") {
			return nil
		}

		return root.Args
	}
	if args("insert").get("objects").Type.matches("[]"+t.list+"_insert_input", "INPUT_OBJECT") &&
		sc.Insert.Inputs.scalar("content", "String") {
		caps.insert = sc.Insert.Inputs
	}

	if !sc.idFilter(sc.MemFilter.Inputs) {
		return
	}

	where := t.list + "_bool_exp"

	update := args("update")
	if update.get("where").Type.matches(where, "INPUT_OBJECT") &&
		update.get("_set").Type.matches(t.list+"_set_input", "INPUT_OBJECT") &&
		(sc.Set.Inputs.scalar("content", "String") || sc.Set.Inputs.scalar("alwaysPresent", "Boolean")) {
		caps.update = sc.Set.Inputs
	}

	caps.delete = args("delete").get("where").Type.matches(where, "INPUT_OBJECT")
}
