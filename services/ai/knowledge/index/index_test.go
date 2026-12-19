package index_test

import (
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/ai/knowledge/index"
	"github.com/nhost/nhost/services/ai/knowledge/index/mock"
	"go.uber.org/mock/gomock"
)

func TestKnowledgeFileConfiguration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		endpoint, secret string
		valid            bool
	}{
		{"https://storage.example/v1", "fixture", true},
		{"http://storage:8000/v1/", "fixture", true},
		{"https://storage.example/v1", "", false},
		{"", "fixture", false},
		{"file:///tmp/storage", "fixture", false},
		{"https://user:fixture@storage.example", "fixture", false},
		{"https://storage.example?key=fixture", "fixture", false},
		{"https://storage.example#fixture", "fixture", false},
	}
	for _, tt := range tests {
		t.Run(tt.endpoint, func(t *testing.T) {
			t.Parallel()
			db := mock.NewMockdatabase(gomock.NewController(t))

			worker, err := index.NewFiles(db, tt.endpoint, tt.secret)
			if (worker != nil) != tt.valid || (err == nil) != tt.valid ||
				err != nil && strings.Contains(err.Error(), "fixture") {
				t.Fatal("unexpected Storage URL validation or leaked setting")
			}
		})
	}
}

func TestKnowledgeIndexNew(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		model      string
		dimensions int64
		valid      bool
	}{
		{"minimum", "a", 1, true},
		{"maximum", "a", 4096, true},
		{"blank", "   ", 3, false},
		{"oversized model", strings.Repeat("a", 257), 3, false},
		{"negative", "a", -1, false},
		{"zero", "a", 0, false},
		{"oversized vector", "a", 4097, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)

			idx, err := index.New(
				mock.NewMockdatabase(ctrl),
				mock.NewMockgenerator(ctrl),
				index.Config{
					Provider: "test", Model: tt.model, Dimensions: tt.dimensions,
				},
				"",
			)
			if (err == nil) != tt.valid {
				t.Fatalf("New() error = %v", err)
			}

			if idx != nil && idx.Lookup("document", "id", 1, sha256.Sum256(nil)) != nil {
				t.Fatal("cold snapshot returned a hit")
			}
		})
	}
}
