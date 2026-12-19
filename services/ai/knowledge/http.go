package knowledge

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	requestBytes   = 16 << 10
	requestTimeout = 8 * time.Second
	defaultWindow  = 8 << 10
	maxWindow      = 32 << 10
)

var (
	errInvalid  = errors.New("invalid knowledge request")
	errNotFound = errors.New("knowledge entry not found")
)

func decode(ctx context.Context, c *gin.Context, target any) bool {
	c.Header("Cache-Control", "no-store")

	// A context deadline alone does not interrupt a slow incoming body.
	deadline, _ := ctx.Deadline()
	if err := http.NewResponseController(c.Writer).SetReadDeadline(deadline); err != nil &&
		!errors.Is(err, http.ErrNotSupported) {
		respond(c, nil, errGraphQLUnavailable)
		return false
	}

	body := http.MaxBytesReader(c.Writer, c.Request.Body, requestBytes)
	if err := json.UnmarshalRead(body, target, json.RejectUnknownMembers(true)); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request too large"})
		} else {
			respond(c, nil, errInvalid)
		}

		return false
	}

	return true
}

func respond(c *gin.Context, result any, err error) {
	switch {
	case err == nil:
		c.JSON(http.StatusOK, result)
	case errors.Is(err, errInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": errInvalid.Error()})
	case errors.Is(err, errCredentials):
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
	case errors.Is(err, errNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": errNotFound.Error()})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "knowledge unavailable"})
	}
}

func defaultSearchRequest() searchRequest {
	return searchRequest{
		Query:   "",
		Sources: []string{document, memory, autoEmbeddings, storage},
		Limit:   defaultLimit,
	}
}

// HandleSearch combines case-insensitive literal matches with optional semantic
// matches. Omitting source_types searches all supported sources.
func (s *Service) HandleSearch(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), requestTimeout)
	defer cancel()

	q := defaultSearchRequest()
	if !decode(ctx, c, &q) {
		return
	}

	result, err := s.search(ctx, c.Request.Header, q)
	respond(c, result, err)
}

type readRequest struct {
	Ref    reference `json:"ref"`
	Offset int       `json:"byte_offset"`
	Limit  int       `json:"byte_limit"`
}

type readResponse struct {
	citation

	Content string `json:"content"`
	Next    int    `json:"next_byte_offset,omitempty"`
	Changed bool   `json:"changed"`
}

func defaultReadRequest() readRequest {
	var q readRequest

	q.Limit = defaultWindow

	return q
}

// HandleRead handles POST /knowledge/read. Offsets must be UTF-8 boundaries;
// changed content restarts at byte zero and returns a fresh reference.
func (s *Service) HandleRead(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), requestTimeout)
	defer cancel()

	q := defaultReadRequest()
	if !decode(ctx, c, &q) {
		return
	}

	result, err := s.read(ctx, c.Request.Header, q)
	respond(c, result, err)
}

func (s *Service) read(
	ctx context.Context,
	headers http.Header,
	q readRequest,
) (*readResponse, error) {
	if !q.Ref.valid() || q.Offset < 0 || q.Limit < 1 || q.Limit > maxWindow {
		return nil, errInvalid
	}

	caps, err := s.discover(ctx, headers, q.Ref.Source)
	if err != nil {
		return nil, err
	}

	if q.Ref.Source == autoEmbeddings {
		return s.readAuto(ctx, headers, caps, q)
	}

	a := caps.sources[q.Ref.Source]
	if !a.byPK && !a.byFilter {
		return nil, errNotFound
	}

	if q.Ref.Source == storage {
		return s.readFile(ctx, headers, q)
	}

	n := nativeSource{access: a, transfer: s.client.transfer(headers)}

	item, err := n.lookup(ctx, q.Ref.ID, "id content")
	if err != nil {
		return nil, err
	}

	result, err := readWindow(item, q)
	if err != nil {
		return nil, err
	}

	if err := n.enrich(ctx, []*citation{&result.citation}); err != nil {
		return nil, err
	}

	return result, nil
}

func readWindow(item row, q readRequest) (*readResponse, error) {
	if item.ID != q.Ref.ID || item.Content == "" {
		return nil, errNotFound
	}

	cite := item.cite(q.Ref.Source, q.Offset, 0)

	changed := cite.Ref.Digest != q.Ref.Digest
	if changed {
		cite.Start = 0
	}

	if boundary(item.Content, cite.Start) != cite.Start {
		return nil, errInvalid
	}

	cite.End = boundary(item.Content, cite.Start+q.Limit)

	next := 0
	if cite.End < len(item.Content) {
		if cite.End == cite.Start { // Even one code point won't fit.
			return nil, errInvalid
		}

		next = cite.End
	}

	return &readResponse{
		citation: cite,
		Content:  item.Content[cite.Start:cite.End],
		Next:     next,
		Changed:  changed,
	}, nil
}
