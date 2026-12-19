package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/nhost/nhost/services/ai/knowledge/index"
)

const (
	filePageSize = 32
	fileBytes    = 8 << 20
	fileTimeout  = 4 * time.Second
)

//go:generate mockgen -package mock -destination mock/file_reader.go . fileReader
type fileReader interface {
	Read(ctx context.Context, headers http.Header, version index.FileVersion) (string, error)
}

// SetFileReader enables Storage discovery. Configure once, before serving requests.
func (s *Service) SetFileReader(reader fileReader) {
	s.files = reader
}

const storageTypes = `
  files: __type(name:"files") { ...Columns }
  fileFilter: __type(name:"files_bool_exp") { ...Inputs }
  fileOrder: __type(name:"files_order_by") { ...Inputs }`

// Storage's GetFile always selects the complete FileMetadataFragment by PK.
// A list grant alone cannot download a file, even if it includes the ETag.
func (sc *schema) fileAccess() (access, error) {
	var a access

	t := table{list: "files", one: "file"}

	one := sc.Roots.Query.Fields.get(t.one)
	if !one.Type.matches(t.list, "OBJECT") || !one.Args.scalar("id", "uuid") {
		return a, nil
	}

	columns := sc.Files.Fields
	if len(columns) == 0 {
		return a, errGraphQLUnavailable
	}

	for name, scalar := range map[string]string{
		"id": "uuid", "name": "String", "size": "Int", "bucketId": "String", "etag": "String",
		"createdAt": "timestamptz", "updatedAt": "timestamptz", "isUploaded": "Boolean",
		"mimeType": "String", "uploadedByUserId": "uuid", "metadata": "jsonb",
	} {
		if !columns.scalar(name, scalar) {
			return a, nil
		}
	}

	a.byPK = true
	list := sc.Roots.Query.Fields.get(t.list)

	filter, order := sc.FileFilter.Inputs, sc.FileOrder.Inputs
	if t.listable(list) && (filter == nil || order == nil) {
		return a, errGraphQLUnavailable
	}

	a.search = t.listable(list) && sc.idFilter(filter) &&
		sc.idOrder(t, list, order) && sc.Boolean.Inputs.scalar("_eq", "Boolean") &&
		filter.get("isUploaded").Type.matches("Boolean_comparison_exp", "INPUT_OBJECT")

	a.mimeFilter = sc.fileMIMEFilter()

	return a, nil
}

// A broader prefix is safe when Hasura lacks case-insensitive regexes.
// Always check the projected MIME type before downloading.
func (sc *schema) fileMIMEFilter() map[string]string {
	if !sc.FileFilter.Inputs.get("mimeType").Type.matches("String_comparison_exp", "INPUT_OBJECT") {
		return nil
	}

	switch {
	case sc.Text.Inputs.scalar("_iregex", "String"):
		return map[string]string{"_iregex": index.FileMIMEPattern}
	case sc.Text.Inputs.scalar("_ilike", "String"):
		return map[string]string{"_ilike": "text/%"}
	default:
		return nil
	}
}

const fileFields = `id updatedAt etag size mimeType isUploaded`

func (s *Service) readFile(
	ctx context.Context,
	headers http.Header,
	q readRequest,
) (*readResponse, error) {
	const query = `query KnowledgeFile($id:uuid!) { file(id:$id) { ` + fileFields + ` } }`

	data, err := s.client.execute(ctx, headers, query, map[string]any{"id": q.Ref.ID})
	if err != nil {
		return nil, err
	}

	var (
		result struct {
			File json.RawMessage `json:"file"`
		}
		v index.FileVersion
	)
	if json.Unmarshal(data, &result) != nil || json.Unmarshal(result.File, &v) != nil {
		return nil, errGraphQLUnavailable
	}

	if v.ID != q.Ref.ID || !v.Eligible() {
		return nil, errNotFound
	}

	text, err := s.files.Read(ctx, headers, v)
	if errors.Is(err, index.ErrFilePending) {
		return nil, errNotFound
	}

	if err != nil {
		return nil, errGraphQLUnavailable
	}

	var item row

	item.ID, item.Content = v.ID, text

	return readWindow(item, q)
}

func filePage(
	ctx context.Context,
	transfer *transfer,
	cursor string,
	limit int,
	mimeFilter map[string]string,
) ([]index.FileVersion, error) {
	const query = `query KnowledgeFiles($where:files_bool_exp!, $limit:Int!) {
  files(where:$where, order_by:{id:asc}, limit:$limit) { ` + fileFields + ` }
}`

	where := map[string]any{"isUploaded": map[string]bool{"_eq": true}}
	if mimeFilter != nil {
		where["mimeType"] = mimeFilter
	}

	if cursor != "" {
		where["id"] = map[string]string{"_gt": cursor}
	}

	data, err := transfer.execute(ctx, query, map[string]any{"where": where, "limit": limit})
	if err != nil {
		return nil, err
	}

	var result struct {
		Files []index.FileVersion `json:"files"`
	}
	if json.Unmarshal(data, &result) != nil || result.Files == nil || len(result.Files) > limit {
		return nil, errGraphQLUnavailable
	}

	return result.Files, nil
}

type fileScan struct {
	ranking

	cursor    string
	literal   *regexp.Regexp
	remaining int
	verified  bool
}

// Page the caller's metadata, never the private jobs. Even the partial flag must
// not depend on the existence, index state or contents of denied files.
func (s *Service) rankFiles(
	ctx context.Context,
	headers http.Header,
	q searchRequest,
	mimeFilter map[string]string,
) ranking {
	ctx, cancel := context.WithTimeout(ctx, fileTimeout)
	defer cancel()

	transfer := s.client.transfer(headers)

	var scan fileScan

	scan.literal = regexp.MustCompile("(?i)" + regexp.QuoteMeta(q.Query))
	scan.matches = make([]match, 0)
	scan.remaining = fileBytes

pages:
	for scanned := 0; ; {
		if scanned >= maxRows {
			scan.partial = true
			break
		}

		limit := min(filePageSize, maxRows-scanned)

		files, err := filePage(ctx, transfer, scan.cursor, limit, mimeFilter)
		if err != nil {
			if errors.Is(err, errCredentials) || scanned == 0 && !errors.Is(err, errGraphQLLimit) {
				scan.err = err
			}

			scan.partial = true

			break
		}

		if len(files) == 0 {
			break
		}

		scanned += len(files)
		for _, v := range files {
			if !scan.visit(ctx, s.files, headers, v) {
				break pages
			}
		}
	}

	sortMatches(scan.matches)

	return scan.ranking
}

func (scan *fileScan) visit(
	ctx context.Context,
	reader fileReader,
	headers http.Header,
	v index.FileVersion,
) bool {
	if v.ID == "" { // Masked keys sort last.
		return false
	}

	if !validID(v.ID) || v.ID <= scan.cursor {
		scan.err = errGraphQLUnavailable
		return false
	}

	scan.cursor = v.ID
	if !v.Eligible() {
		return true
	}

	if v.Size > scan.remaining || ctx.Err() != nil {
		scan.partial = true
		return false
	}

	scan.remaining -= v.Size

	text, err := reader.Read(ctx, headers, v)
	if err != nil {
		scan.partial = true
		if !errors.Is(err, index.ErrFilePending) && !scan.verified {
			scan.err = errGraphQLUnavailable
		}

		return true
	}

	if text != "" {
		scan.verified = true
		scan.err = nil

		var item row

		item.ID, item.Content = v.ID, text
		scan.add(storage, item, scan.literal)
	}

	return true
}
