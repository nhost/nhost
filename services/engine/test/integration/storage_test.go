//go:build integration

package integration_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const filesPath = "/storage/v1/files"

func (e endpoint) upload(t *testing.T, user session, data []byte, format string) string {
	t.Helper()

	data, contentType := multipartUpload(t, data, format)
	req := e.request(t, "POST", filesPath, bytes.NewReader(data))
	req.Header.Set("Content-Type", contentType)

	return uploadedID(t, send(t, req, user.AccessToken, 201))
}

func multipartUpload(t *testing.T, data []byte, format string) ([]byte, string) {
	t.Helper()

	var buf bytes.Buffer

	writer := multipart.NewWriter(&buf)
	check(t, writer.WriteField("bucket-id", "default"))
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file[]"; filename="upload.` + format + `"`},
		"Content-Type":        {"image/" + format},
	})
	check(t, err)
	_, err = part.Write(data)
	check(t, err)
	check(t, writer.Close())

	return buf.Bytes(), writer.FormDataContentType()
}

func uploadedID(t *testing.T, res response) string {
	t.Helper()

	type uploadResponse struct {
		Processed []struct {
			ID string `json:"id"`
		} `json:"processedFiles"`
	}

	result := decode[uploadResponse](t, res)
	if len(result.Processed) != 1 || result.Processed[0].ID == "" {
		t.Fatal("expected one uploaded file ID")
	}

	return result.Processed[0].ID
}

func fixture(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	check(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 90, 90)), nil))

	return buf.Bytes()
}

func (e endpoint) uploadAndDownload(t *testing.T, owner session) (string, []byte) {
	t.Helper()
	// Exceed Storage's 1 MiB memory limit to force temporary file creation as UID 12345.
	data := append(fixture(t), make([]byte, 1<<20)...)
	id := e.upload(t, owner, data, "jpeg")
	path := filesPath + "/" + id
	download := e.get(t, path, owner.AccessToken, 200)
	assert.True(t, bytes.Equal(data, download.data), "owner download mismatch")

	return path, data
}

func (s *stack) storage(t *testing.T, owner, other session) {
	t.Helper()
	path, data := s.ingress.uploadAndDownload(t, owner)
	s.ingress.get(t, path, other.AccessToken, 404)
	t.Run("signed", func(t *testing.T) { s.ingress.signed(t, path, owner, data) })
	t.Run("codecs", func(t *testing.T) { s.direct.codecs(t, owner) })
}

func (e endpoint) signed(t *testing.T, path string, owner session, data []byte) {
	t.Helper()

	type link struct {
		URL string `json:"url"`
	}

	result := decode[link](t, e.get(t, path+"/presignedurl", owner.AccessToken, 200))

	signed, err := url.Parse(result.URL)
	if err != nil {
		t.Fatal("invalid signed URL")
	}

	assert.Equal(t, "storage.localhost", signed.Host)
	assert.Equal(t, strings.TrimPrefix(path, "/storage")+"/presignedurl/contents", signed.Path)
	query := signed.Query()
	assert.NotEmpty(t, query.Get("X-Amz-Signature"))

	target := "/storage" + signed.Path
	downloaded := e.get(t, target+"?"+signed.RawQuery, "", 200)
	assert.True(t, bytes.Equal(data, downloaded.data), "signed download mismatch")
	e.get(t, strings.TrimSuffix(target, "s")+"?"+signed.RawQuery, "", 404)
	query.Set("X-Amz-Signature", strings.Repeat("0", 64))
	e.get(t, target+"?"+query.Encode(), "", 403)
}

func (e endpoint) codecs(t *testing.T, owner session) {
	t.Helper()

	id := e.upload(t, owner, fixture(t), "jpeg")
	for _, tc := range []struct {
		format, magic string
		offset        int
	}{
		{"webp", "WEBP", 8}, {"avif", "ftypavif", 4}, {"heic", "ftypheic", 4},
	} {
		t.Run(tc.format, func(t *testing.T) {
			encoded := e.get(t, filesPath+"/"+id+"?f="+tc.format+"&w=45", owner.AccessToken, 200)
			assert.Equal(t, "image/"+tc.format, encoded.header.Get("Content-Type"))
			assert.True(
				t,
				len(encoded.data) > tc.offset &&
					bytes.HasPrefix(encoded.data[tc.offset:], []byte(tc.magic)),
			)
			converted := e.upload(t, owner, encoded.data, tc.format)
			decoded := e.get(t, filesPath+"/"+converted+"?f=jpeg", owner.AccessToken, 200)
			img, err := jpeg.Decode(bytes.NewReader(decoded.data))
			check(t, err)
			assert.Equal(t, 45, img.Bounds().Dx())
		})
	}
}
