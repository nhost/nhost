package hasura

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/token"
)

// maxYAMLAliasDepth bounds alias and merge chains, including self-references.
const maxYAMLAliasDepth = 64

// restoreYAMLSelectLimits decodes the first nonempty document again, with an
// independent alias cache. Only the original tokens distinguish quoted strings
// and YAML 1.1 numbers after inline tables have been decoded and re-marshaled.
func restoreYAMLSelectLimits(data []byte, dst any) error {
	var body ast.Node
	if err := yaml.Unmarshal(data, &body); err != nil {
		return fmt.Errorf("reading select permission limits: %w", err)
	}

	if body == nil {
		return nil
	}

	doc := newYAMLDocument(body)
	switch v := dst.(type) {
	case *[]DatabaseMetadata:
		sources := doc.sequence(body)
		if sources == nil || len(sources.Values) != len(*v) {
			return nil
		}

		for i, source := range sources.Values {
			doc.restoreTables(doc.value(source, "tables"), (*v)[i].Tables)
		}
	case *[]TableMetadata:
		doc.restoreTables(body, *v)
	case *TableMetadata:
		doc.restoreTable(body, v)
	}

	return nil
}

// yamlDocument resolves aliases like the decoder: an alias names the latest
// anchor defined before it.
type yamlDocument struct {
	anchors map[string][]*ast.AnchorNode
}

func newYAMLDocument(body ast.Node) yamlDocument {
	anchors := map[string][]*ast.AnchorNode{}

	for _, node := range ast.Filter(ast.AnchorType, body) {
		if anchor, ok := node.(*ast.AnchorNode); ok {
			name := anchor.Name.GetToken().Value
			anchors[name] = append(anchors[name], anchor)
		}
	}

	// In this private AST, !!int &n 10 wraps the anchor in the tag. Once
	// indexed, the anchor can point to the tag and the tag directly to 10,
	// so both the definition and *n resolve just like &n !!int 10.
	if len(anchors) > 0 {
		for _, node := range ast.Filter(ast.TagType, body) {
			tag, ok := node.(*ast.TagNode)
			if !ok {
				continue
			}

			if anchor, ok := tag.Value.(*ast.AnchorNode); ok {
				tag.Value, anchor.Value = anchor.Value, tag
			}
		}
	}

	for _, list := range anchors {
		slices.SortFunc(list, func(a, b *ast.AnchorNode) int {
			return cmp.Compare(a.GetToken().Position.Offset, b.GetToken().Position.Offset)
		})
	}

	return yamlDocument{anchors: anchors}
}

// Include strings are not mappings or sequences. Their own files have
// already been inspected with the anchors defined in those files.
func (d yamlDocument) restoreTables(node ast.Node, dst []TableMetadata) {
	tables := d.sequence(node)
	if tables == nil || len(tables.Values) != len(dst) {
		return
	}

	for i, table := range tables.Values {
		d.restoreTable(table, &dst[i])
	}
}

func (d yamlDocument) restoreTable(node ast.Node, dst *TableMetadata) {
	permissions := d.sequence(d.value(node, "select_permissions"))
	if permissions == nil || len(dst.SelectPermissions) == 0 {
		return
	}

	// Conflicting merges can select a different table even when the roles
	// appear in the same order. Resolve each field with this file's anchors.
	table := d.value(node, "table")

	name, ok := d.stringField(table, "name")
	if !ok || name == "" || name != dst.Table.Name {
		return
	}

	schema, ok := d.stringField(table, "schema")
	if !ok || schema != dst.Table.Schema {
		return
	}

	if d.rolesMatch(permissions.Values, dst.SelectPermissions) {
		for i, permission := range permissions.Values {
			d.restoreGrant(d.value(permission, "permission"), &dst.SelectPermissions[i].Permission)
		}

		return
	}

	d.restoreMatchingGrants(permissions.Values, dst.SelectPermissions)
}

func (d yamlDocument) rolesMatch(permissions []ast.Node, dst []SelectPermission) bool {
	return slices.EqualFunc(permissions, dst, func(node ast.Node, p SelectPermission) bool {
		role, ok := d.stringField(node, "role")
		return ok && role != "" && role == p.Role
	})
}

func (d yamlDocument) stringField(node ast.Node, key string) (string, bool) {
	field, ok := d.lookup(node, key, 0)
	if !ok || field == nil {
		return "", ok // An omitted schema denotes a schema-less table.
	}

	var value string
	if field = d.resolve(field); field == nil || yaml.NodeToValue(field, &value) != nil {
		return "", false
	}

	return value, true
}

// A role must identify one grant on each side. Never replace the decoded
// grant: even when roles agree, columns, filters or root access can differ.
func (d yamlDocument) restoreMatchingGrants(permissions []ast.Node, dst []SelectPermission) {
	byRole := make(map[string]ast.Node, len(permissions))
	for _, permission := range permissions {
		role, ok := d.stringField(permission, "role")
		if !ok || role == "" {
			continue
		}

		if _, duplicate := byRole[role]; duplicate {
			byRole[role] = nil
		} else {
			byRole[role] = d.resolve(d.value(permission, "permission"))
		}
	}

	counts := make(map[string]int, len(dst))
	for _, p := range dst {
		counts[p.Role]++
	}

	for i, p := range dst {
		node := byRole[p.Role]
		if node == nil || counts[p.Role] != 1 {
			continue
		}

		d.restoreGrant(node, &dst[i].Permission)
	}
}

func (d yamlDocument) restoreGrant(node ast.Node, dst *SelectPermissionConfig) {
	limit := d.limit(node, dst.Limit)
	if bytes.Equal(limit, dst.Limit) {
		return
	}

	// The same role can always supply a missing cap, but only the same
	// grant may replace one: the same role can have a different filter.
	missing := dst.Limit == nil || dst.Limit.Kind() == jsontext.KindNull
	if missing || d.matchesGrant(node, *dst) {
		dst.Limit = limit
	}
}

// A fresh decoder on the permission alone cannot see anchors from earlier
// tables. Resolve just this grant, then use the inline decoder's round trip
// so filters and unmodeled keys are compared with the same scalar types.
func (d yamlDocument) matchesGrant(node ast.Node, decoded SelectPermissionConfig) bool {
	value, ok := d.grantValue(node, 0, map[ast.Node]int{})
	if !ok {
		return false
	}

	data, err := yaml.Marshal(value)
	if err != nil {
		return false
	}

	var grant SelectPermissionConfig
	if yaml.Unmarshal(data, &grant) != nil {
		return false
	}

	grant.Limit = decoded.Limit

	return reflect.DeepEqual(grant, decoded)
}

func (d yamlDocument) grantValue(node ast.Node, depth int, visits map[ast.Node]int) (any, bool) {
	// Depth alone does not bound alias fan-out. Limit repeated expansion of
	// the same source node within a grant, not the size of ordinary filters.
	const maxGrantNodeVisits = 256

	node = d.resolve(node)
	if node == nil || depth > maxYAMLAliasDepth || visits[node] >= maxGrantNodeVisits {
		return nil, false
	}

	visits[node]++
	if pairs := d.pairs(node); pairs != nil {
		return d.grantMapping(pairs, depth, visits)
	}

	if list := d.sequence(node); list != nil {
		values := make([]any, len(list.Values))
		for i, item := range list.Values {
			value, ok := d.grantValue(item, depth+1, visits)
			if !ok {
				return nil, false
			}

			values[i] = value
		}

		return values, true
	}

	var scalar any
	if yaml.NodeToValue(node, &scalar) != nil {
		return nil, false
	}

	return scalar, true
}

func (d yamlDocument) grantMapping(
	pairs []*ast.MappingValueNode,
	depth int,
	visits map[ast.Node]int,
) (map[string]any, bool) {
	values := map[string]any{}
	for _, pair := range pairs {
		if pair.Key.IsMergeKey() {
			// As in lookup, later entries win, but the first source in a
			// merge sequence wins each key. Apply those sources in reverse.
			for _, source := range slices.Backward(d.mergeSources(pair.Value)) {
				value, ok := d.grantValue(source, depth+1, visits)

				fields, isMap := value.(map[string]any)
				if !ok || !isMap {
					return nil, false
				}

				maps.Copy(values, fields)
			}

			continue
		}

		key, ok := d.keyName(pair.Key)
		if !ok {
			return nil, false
		}

		value, ok := d.grantValue(pair.Value, depth+1, visits)
		if !ok {
			return nil, false
		}

		values[key] = value
	}

	return values, true
}

// An absent key means no limit. An unresolved key must not clear a cap
// already decoded by the first pass.
func (d yamlDocument) limit(permission ast.Node, decoded jsontext.Value) jsontext.Value {
	node, ok := d.lookup(permission, "limit", 0)
	if !ok {
		return decoded
	}

	if node == nil {
		return nil
	}

	node = d.resolve(node)
	if node == nil {
		return decoded
	}

	var value any
	if yaml.NodeToValue(node, &value) != nil {
		return jsontext.Value(`"unrepresentable YAML value"`)
	}

	return selectLimitYAML(node, value)
}

//nolint:ireturn // goccy's YAML AST is an interface hierarchy; callers switch on node types.
func (d yamlDocument) value(node ast.Node, key string) ast.Node {
	value, _ := d.lookup(node, key, 0)

	return value
}

// lookup follows Hasura's CLI: a later key or merge overrides an earlier
// one, and a merge takes the first mapping that has the key. A nil node
// with true means the mapping was understood but did not contain the key.
//
//nolint:ireturn // goccy's YAML AST is an interface hierarchy; callers switch on node types.
func (d yamlDocument) lookup(node ast.Node, key string, depth int) (ast.Node, bool) {
	if depth > maxYAMLAliasDepth {
		return nil, false
	}

	pairs := d.pairs(node)
	if pairs == nil {
		return nil, false
	}

	var found ast.Node
	for _, pair := range pairs {
		if !pair.Key.IsMergeKey() {
			name, ok := d.keyName(pair.Key)
			if !ok {
				return nil, false
			}

			if name == key {
				found = pair.Value
			}

			continue
		}

		for _, source := range d.mergeSources(pair.Value) {
			merged, ok := d.lookup(source, key, depth+1)
			if !ok {
				return nil, false
			}

			if merged != nil {
				found = merged

				break
			}
		}
	}

	return found, true
}

func (d yamlDocument) mergeSources(node ast.Node) []ast.Node {
	if list := d.sequence(node); list != nil {
		return list.Values
	}

	return []ast.Node{node}
}

func (d yamlDocument) keyName(key ast.MapKeyNode) (string, bool) {
	node := d.resolve(key)
	if tag, ok := node.(*ast.TagNode); ok &&
		token.ReservedTagKeyword(tag.Start.Value) == token.StringTag {
		node = d.resolve(tag.Value)
	}

	text, ok := node.(*ast.StringNode)
	if !ok {
		return "", false
	}

	return text.Value, true
}

// resolve follows anchors and aliases to the node they stand for. An alias
// names the latest anchor defined before it, as in the decoder.
//
//nolint:ireturn // goccy's YAML AST is an interface hierarchy; callers switch on node types.
func (d yamlDocument) resolve(node ast.Node) ast.Node {
	for range maxYAMLAliasDepth {
		switch n := node.(type) {
		case *ast.MappingKeyNode:
			node = n.Value
		case *ast.AnchorNode:
			node = n.Value
		case *ast.AliasNode:
			at := n.GetToken().Position.Offset
			node = nil

			for _, anchor := range d.anchors[n.Value.GetToken().Value] {
				if anchor.GetToken().Position.Offset >= at {
					break
				}

				node = anchor.Value
			}
		default:
			return node
		}
	}

	return nil
}

// pairs returns a mapping's entries, dropping a collection tag such as !!map.
func (d yamlDocument) pairs(node ast.Node) []*ast.MappingValueNode {
	node = d.resolve(node)
	if tag, ok := node.(*ast.TagNode); ok {
		node = d.resolve(tag.Value)
	}

	switch n := node.(type) {
	case *ast.MappingNode:
		return n.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{n}
	default:
		return nil
	}
}

func (d yamlDocument) sequence(node ast.Node) *ast.SequenceNode {
	node = d.resolve(node)
	if tag, ok := node.(*ast.TagNode); ok {
		node = d.resolve(tag.Value)
	}

	sequence, _ := node.(*ast.SequenceNode)

	return sequence
}

// yaml11Float is YAML 1.1's float syntax, which Hasura's CLI uses: an optional
// dot and an exponent with an explicit sign. A plain token such as 1e2 that is
// neither an integer nor a float is a string.
var yaml11Float = regexp.MustCompile(`^[-+]?[0-9]*\.?[0-9]+([eE][-+][0-9]+)?$`)

// selectLimitYAML returns the limit Hasura stores for a YAML value once its CLI
// has converted the file to JSON. Integers keep their value. Floats go through
// float64, so 10.0000000000000001 becomes 10 and 9223372036854775807.0
// overflows. Plain tokens the CLI reads as strings stay strings.
func selectLimitYAML(node ast.Node, value any) jsontext.Value {
	if tag, ok := node.(*ast.TagNode); ok && isNumericYAMLTag(tag) {
		scalar, ok := tag.Value.(ast.ScalarNode)
		if !ok || scalar.GetValue() == nil {
			return jsontext.Value(`"invalid YAML numeric tag"`)
		}

		text := scalar.GetToken().Value

		// Hasura's CLI cannot convert a !!float value to JSON and refuses it.
		if token.ReservedTagKeyword(tag.Start.Value) == token.FloatTag {
			return yamlLimitString(text)
		}

		if raw, ok := yaml11Integer(text); ok {
			return raw
		}

		value = scalar.GetValue()
	} else if node != nil {
		switch tk := node.GetToken(); tk.Type { //nolint:exhaustive // Other YAML forms use the decoded value.
		case token.IntegerType, token.BinaryIntegerType, token.OctetIntegerType,
			token.HexIntegerType, token.FloatType, token.StringType:
			return yaml11Scalar(tk.Value)
		}
	}

	raw, err := computedYAMLJSON(value)
	if err != nil && raw.Kind() == 'n' {
		// Non-finite YAML numbers have no JSON equivalent. Do not let the
		// null fallback turn a malformed limit into an absent one.
		if number, ok := value.(float64); ok {
			return jsontext.Value(strconv.Quote(fmt.Sprint(number)))
		}

		return jsontext.Value(`"unrepresentable YAML value"`)
	}

	return raw
}

func isNumericYAMLTag(tag *ast.TagNode) bool {
	kind := token.ReservedTagKeyword(tag.Start.Value)

	return tag.Directive == nil && (kind == token.IntegerTag || kind == token.FloatTag)
}

// yaml11Scalar reads a plain scalar as YAML 1.1 does.
func yaml11Scalar(text string) jsontext.Value {
	if raw, ok := yaml11Integer(text); ok {
		return raw
	}

	plain := yaml11NumberText(text)
	if yaml11Float.MatchString(plain) {
		if number, err := strconv.ParseFloat(plain, 64); err == nil {
			if raw, err := computedYAMLJSON(number); err == nil {
				return raw
			}
		}
	}

	return yamlLimitString(text)
}

// Hasura's CLI checks the first character before removing numeric separators.
// A leading underscore makes the whole scalar a string, even in _10.0.
func yaml11NumberText(text string) string {
	if strings.HasPrefix(text, "_") {
		return text
	}

	return strings.ReplaceAll(text, "_", "")
}

// yaml11Integer reads YAML 1.1 integers, including 010 (octal), 0x10 and 1_000.
func yaml11Integer(text string) (jsontext.Value, bool) {
	plain := yaml11NumberText(text)
	if number, err := strconv.ParseInt(plain, 0, 64); err == nil {
		return jsontext.Value(strconv.FormatInt(number, 10)), true
	}

	if number, err := strconv.ParseUint(plain, 0, 64); err == nil {
		return jsontext.Value(strconv.FormatUint(number, 10)), true
	}

	return nil, false
}

func yamlLimitString(text string) jsontext.Value {
	raw, err := computedYAMLJSON(text)
	if err != nil {
		return jsontext.Value(`"unrepresentable YAML value"`)
	}

	return raw
}
