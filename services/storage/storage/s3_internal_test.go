package storage

import (
	"errors"
	"io/fs"
	"testing"
)

func TestObjectKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, root, file, want string
		wantErr                error
	}{
		{name: "no prefix", file: "sample.txt", want: "sample.txt"},
		{name: "nested", root: "project", file: "docs/a b", want: "project/docs/a b"},
		{name: "literal percent", root: "project", file: "%2e%2e", want: "project/%2e%2e"},
		{name: "empty", root: "project", wantErr: fs.ErrInvalid},
		{name: "dot", root: "project", file: ".", wantErr: fs.ErrInvalid},
		{name: "absolute", root: "project", file: "/file", wantErr: fs.ErrInvalid},
		{name: "parent", root: "project", file: "../other/file", wantErr: fs.ErrInvalid},
		{name: "nested parent", root: "project", file: "docs/../file", wantErr: fs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := S3{rootFolder: tt.root}

			got, err := s.objectKey(tt.file)
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Fatalf(
					"objectKey(%q) = %q, %v; want %q, %v",
					tt.file,
					got,
					err,
					tt.want,
					tt.wantErr,
				)
			}
		})
	}
}
