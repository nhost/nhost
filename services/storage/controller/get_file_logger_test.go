package controller_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/services/storage/api"
	"github.com/nhost/nhost/services/storage/controller"
	"github.com/nhost/nhost/services/storage/controller/mock"
	"github.com/nhost/nhost/services/storage/image"
	gomock "go.uber.org/mock/gomock"
)

var errImageRead = errors.New("image read failed")

// failingImageBody fails every read, with an error or a panic, so the image
// transformer fails before decoding anything.
type failingImageBody struct {
	panics bool
}

func (b failingImageBody) Read([]byte) (int, error) {
	if b.panics {
		panic("image read panicked")
	}

	return 0, errImageRead
}

func (failingImageBody) Close() error {
	return nil
}

// TestGetFileLogsImageManipulationThroughRequestLogger checks that image
// manipulation failures, including a panic recovered in the transform
// goroutine, are logged through the request logger carried by the context.
func TestGetFileLogsImageManipulationThroughRequestLogger(t *testing.T) {
	t.Parallel()

	const fileID = "55af1e60-0f28-454e-885e-ea6aab2bb288"

	cases := []struct {
		name        string
		body        failingImageBody
		wantMessage string
	}{
		{
			name:        "transform error",
			body:        failingImageBody{panics: false},
			wantMessage: "image manipulation failed",
		},
		{
			name:        "transform panic",
			body:        failingImageBody{panics: true},
			wantMessage: "panic in image manipulation",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			c := gomock.NewController(t)

			metadataStorage := mock.NewMockMetadataStorage(c)
			contentStorage := mock.NewMockContentStorage(c)

			metadataStorage.EXPECT().GetFileByID(
				gomock.Any(), fileID, gomock.Any(),
			).Return(api.FileMetadata{
				Id:               fileID,
				Name:             "nhost.jpg",
				Size:             64,
				BucketId:         "default",
				Etag:             `"` + fileID + `"`,
				CreatedAt:        time.Date(2021, 12, 27, 9, 58, 11, 0, time.UTC),
				UpdatedAt:        time.Date(2021, 12, 27, 9, 58, 11, 0, time.UTC),
				IsUploaded:       true,
				MimeType:         "image/jpeg",
				UploadedByUserId: new("0f7f0ff0-f945-4597-89e1-3636b16775cd"),
			}, nil)

			metadataStorage.EXPECT().GetBucketByID(
				gomock.Any(), "default", gomock.Any(),
			).Return(controller.BucketMetadata{
				ID:                   "default",
				MinUploadFile:        0,
				MaxUploadFile:        100,
				PresignedURLsEnabled: true,
				DownloadExpiration:   30,
				CreatedAt:            "2021-12-15T13:26:52.082485+00:00",
				UpdatedAt:            "2021-12-15T13:26:52.082485+00:00",
				CacheControl:         "max-age=3600",
			}, nil)

			contentStorage.EXPECT().GetFile(
				gomock.Any(), fileID, gomock.Any(),
			).Return(
				&controller.File{
					StatusCode:    http.StatusOK,
					Etag:          `"` + fileID + `"`,
					Body:          tc.body,
					ContentLength: 64,
					ExtraHeaders:  make(http.Header),
				},
				nil,
			)

			ctrl := controller.New(
				"http://asd",
				"/v1",
				"asdasd",
				metadataStorage,
				contentStorage,
				image.NewTransformer(0, 0, 0),
				nil,
				slog.New(slog.DiscardHandler),
			)

			var logBuffer bytes.Buffer

			logger := slog.New(slog.NewJSONHandler(&logBuffer, nil)).With(
				slog.String("service", "storage"),
			)
			ctx := oapimw.LoggerToContext(t.Context(), logger)

			resp, err := ctrl.GetFile(
				ctx,
				api.GetFileRequestObject{
					Id:     fileID,
					Params: api.GetFileParams{W: new(100)},
				},
			)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if _, ok := resp.(*controller.APIError); !ok {
				t.Fatalf("response = %T; want *controller.APIError", resp)
			}

			assertLogged(t, &logBuffer, tc.wantMessage, "storage")
		})
	}
}

// assertLogged fails unless buf holds an ERROR record with message and service.
func assertLogged(t *testing.T, buf *bytes.Buffer, message, service string) {
	t.Helper()

	scanner := bufio.NewScanner(buf)
	for scanner.Scan() {
		var record struct {
			Level   string `json:"level"`
			Message string `json:"msg"`
			Service string `json:"service"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			t.Fatalf("failed to decode log record %q: %v", scanner.Text(), err)
		}

		if record.Message == message {
			if record.Level != "ERROR" || record.Service != service {
				t.Errorf(
					"record %q: level %q, service %q; want ERROR, %q",
					message, record.Level, record.Service, service,
				)
			}

			return
		}
	}

	t.Errorf("no %q record in request log:\n%s", message, buf.String())
}
