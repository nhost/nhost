package client_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nhost/nhost/services/storage/api"
	"github.com/nhost/nhost/services/storage/client"
)

func TestLastModifiedRoundTrip(t *testing.T) {
	t.Parallel()

	const want = "Mon, 27 Dec 2021 09:58:11 UTC"

	recorder := httptest.NewRecorder()

	response := api.GetFile200ApplicationoctetStreamResponse{
		Body: strings.NewReader("file"),
		Headers: api.GetFile200ResponseHeaders{
			LastModified: new(api.Date(2021, time.December, 27, 9, 58, 11, 123, time.UTC)),
		},
	}
	if err := response.VisitGetFileResponse(recorder); err != nil {
		t.Fatal(err)
	}

	if got := recorder.Header().Get("Last-Modified"); got != want {
		t.Fatalf("Last-Modified = %q, want %q", got, want)
	}

	parsed, err := client.ParseGetFileR(recorder.Result())
	if err != nil {
		t.Fatal(err)
	}

	if parsed.Headers200 == nil || parsed.Headers200.LastModified == nil {
		t.Fatal("missing Last-Modified header in client response")
	}

	got, err := parsed.Headers200.LastModified.MarshalText()
	if err != nil || string(got) != want {
		t.Fatalf("client date = %q, %v; want %q, nil", got, err, want)
	}
}
