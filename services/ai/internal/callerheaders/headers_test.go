package callerheaders_test

import (
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/internal/callerheaders"
)

func TestForward(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  http.Header
		want http.Header
	}{
		{
			name: "anonymous",
			src: http.Header{
				"Authorization": {""}, "Cookie": {"session"}, "X-Hasurax-Role": {"other"},
			},
			want: http.Header{"Content-Type": {"application/json"}},
		},
		{
			name: "first bearer and repeated session headers",
			src: http.Header{
				"Authorization":  {"Bearer first", "Bearer second"},
				"x-hAsUrA-gRoUp": {"one", "two"},
				"Content-Type":   {"text/plain"}, "X-Forwarded-For": {"proxy"},
			},
			want: http.Header{
				"Authorization": {"Bearer first"}, "X-Hasura-Group": {"one", "two"},
				"Content-Type": {"application/json"},
			},
		},
		{
			name: "impersonation",
			src: http.Header{
				"X-Hasura-Admin-Secret": {"caller"}, "X-Hasura-Role": {"user"},
				"X-Hasura-User-Id": {"alice"},
			},
			want: http.Header{
				"X-Hasura-Admin-Secret": {"caller"}, "X-Hasura-Role": {"user"},
				"X-Hasura-User-Id": {"alice"}, "Content-Type": {"application/json"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			src := tt.src.Clone()
			got := http.Header{"Content-Type": {"application/json"}}
			callerheaders.Forward(got, src)

			for _, values := range src {
				values[0] = "changed"
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("forwarded headers (-want +got):\n%s", diff)
			}
		})
	}
}
