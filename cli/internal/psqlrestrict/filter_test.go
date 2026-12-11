package psqlrestrict

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestStrip(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "removes restriction commands",
			input: "\\restrict hasura\nSELECT 1;\n\\unrestrict hasura\n",
			want:  "SELECT 1;\n",
		},
		{
			name:  "handles CRLF",
			input: "\\restrict hasura\r\nSELECT 1;\r\n\\unrestrict hasura\r\n",
			want:  "SELECT 1;\r\n",
		},
		{
			name:  "preserves similar commands and SQL strings",
			input: "\\restricted hasura\nSELECT '\\restrict value';\n",
			want:  "\\restricted hasura\nSELECT '\\restrict value';\n",
		},
		{
			name:  "handles final line without newline",
			input: "SELECT 1;\n\\unrestrict hasura",
			want:  "SELECT 1;\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Strip([]byte(tc.input)); !bytes.Equal(got, []byte(tc.want)) {
				t.Fatalf("Strip() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFilterSQLFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	seed := filepath.Join(nested, "animals.sql")
	contents := []byte("\\restrict hasura\nINSERT INTO animals VALUES ('cat');\n\\unrestrict hasura\n")
	if err := os.WriteFile(seed, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(other, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := FilterSQLFiles(root); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(seed)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(got, []byte("\\restrict")) || bytes.Contains(got, []byte("\\unrestrict")) {
		t.Fatalf("restriction commands remain in seed: %q", got)
	}
	if !bytes.Contains(got, []byte("INSERT INTO animals")) {
		t.Fatalf("SQL contents were lost: %q", got)
	}

	gotOther, err := os.ReadFile(other)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotOther, contents) {
		t.Fatal("non-SQL file was modified")
	}

	if err := FilterSQLFiles(root); err != nil {
		t.Fatalf("second filter pass should be idempotent: %v", err)
	}
}
