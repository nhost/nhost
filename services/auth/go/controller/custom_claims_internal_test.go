package controller

import (
	"reflect"
	"testing"

	"k8s.io/client-go/util/jsonpath"
)

func TestJSONPathFindResultsDoesNotChangeParsedPath(t *testing.T) {
	t.Parallel()

	parsed := jsonpath.New("departments")
	if err := parsed.Parse("{ .departments[*].id }"); err != nil {
		t.Fatalf("Parse() err = %v; want nil", err)
	}

	before := *parsed
	path := jsonPath{path: "departments[*].id", jpath: parsed}

	if _, err := path.findResults(map[string]any{
		"departments": []any{map[string]any{"id": "department-1"}},
	}); err != nil {
		t.Fatalf("findResults() err = %v; want nil", err)
	}

	if !reflect.DeepEqual(before, *parsed) {
		t.Error("findResults() changed the parsed JSONPath")
	}
}
