package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/nhost/nhost/services/ai/internal/callerheaders"
)

// Pins need neither a citation nor a searchable key. Use the primary key when
// possible, or sort by the visible text if the ID is hidden or masked.
func (sc *schema) pinOrder(mem table) string {
	list := sc.Roots.Query.Fields.get(mem.list)
	columns := sc.Memories.Fields
	filter := sc.MemFilter.Inputs

	order := sc.MemOrder.Inputs
	if !mem.listable(list) ||
		!list.Args.get("order_by").Type.matches("[]"+mem.list+"_order_by", "INPUT_OBJECT") ||
		!columns.scalar("content", "String") || !columns.scalar("alwaysPresent", "Boolean") ||
		!filter.get("alwaysPresent").Type.matches("Boolean_comparison_exp", "INPUT_OBJECT") ||
		!filter.get("content").Type.matches("String_comparison_exp", "INPUT_OBJECT") ||
		!sc.Boolean.Inputs.scalar("_eq", "Boolean") ||
		!sc.Text.Inputs.scalar("_is_null", "Boolean") ||
		sc.Direction.Values.get("asc").Name == "" {
		return ""
	}

	if columns.get("id").Type.Kind == "NON_NULL" && columns.scalar("id", "uuid") &&
		order.get("id").Type.matches("order_by", "ENUM") {
		return "id"
	}

	if order.get("content").Type.matches("order_by", "ENUM") {
		return "content"
	}

	return ""
}

// PinnedMemories binds a reader to this caller, not to the session owner.
// Never automatically send an administrator's unrestricted view to a model.
// Explicit Knowledge operations still use the caller's full permissions.
func (s *Service) PinnedMemories(headers http.Header) func(context.Context) []string {
	caller := make(http.Header)
	callerheaders.Forward(caller, headers)

	role := strings.TrimSpace(caller.Get("X-Hasura-Role"))
	if len(caller.Values("X-Hasura-Role")) > 1 || strings.EqualFold(role, "admin") {
		return nil
	}

	if role == "" && (caller.Values("X-Hasura-Admin-Secret") != nil ||
		caller.Values("X-Hasura-Access-Key") != nil) {
		return nil
	}

	return func(ctx context.Context) []string {
		return s.pins(ctx, caller)
	}
}

// A tool or approval can change both grants and rows. Recheck both before
// each invocation, with one short deadline. Optional context fails closed:
// never reuse an earlier result or surface a partial response or diagnostic.
func (s *Service) pins(ctx context.Context, caller http.Header) []string {
	const maxPins = 20

	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()

	caps, err := s.discover(ctx, caller, false)
	if err != nil || caps.pinOrder == "" {
		return nil
	}

	query := fmt.Sprintf(`query KnowledgePins {
  rows: %s(where:{alwaysPresent:{_eq:true}, content:{_is_null:false}}, order_by:[{%s:asc}], limit:%d) {
    content alwaysPresent
  }
}`, s.tables[memory].list, caps.pinOrder, maxPins)

	data, err := s.client.execute(ctx, caller, query, nil)
	if err != nil {
		return nil
	}

	var result struct {
		Rows []struct {
			Content       string `json:"content"`
			AlwaysPresent bool   `json:"alwaysPresent"`
		} `json:"rows"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Rows) > maxPins || ctx.Err() != nil {
		return nil
	}

	var notes []string
	for _, row := range result.Rows {
		if row.AlwaysPresent && row.Content != "" {
			notes = append(notes, row.Content)
		}
	}

	return notes
}
