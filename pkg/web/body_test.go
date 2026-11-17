package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// trackBody counts Close calls on a request body so tests can assert
// the decompressing wrapper releases the stream underneath it.
type trackBody struct {
	*bytes.Reader
	closes int
}

func (b *trackBody) Close() error {
	b.closes++
	return nil
}

func gzipBytes(t *testing.T, plain string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(plain)); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func TestRequestBody(t *testing.T) {
	const payload = `[{"score":42}]`
	compressed := gzipBytes(t, payload)

	tt := []struct {
		name     string
		encoding string
		body     []byte
		want     string
		wantErr  bool
	}{
		{
			name: "no content encoding passes through",
			body: []byte(payload),
			want: payload,
		},
		{
			name:     "identity encoding passes through",
			encoding: "identity",
			body:     []byte(payload),
			want:     payload,
		},
		{
			name:     "encoding is matched case and space insensitively",
			encoding: "  GZIP  ",
			body:     compressed,
			want:     payload,
		},
		{
			name:     "gzip encoding is decompressed",
			encoding: "gzip",
			body:     compressed,
			want:     payload,
		},
		{
			name:     "gzip encoding with a plain body is an error",
			encoding: "gzip",
			body:     []byte(payload),
			wantErr:  true,
		},
		{
			name:     "gzip encoding with an empty body is an error",
			encoding: "gzip",
			body:     nil,
			wantErr:  true,
		},
		{
			name:     "unsupported encoding is an error",
			encoding: "deflate",
			body:     []byte(payload),
			wantErr:  true,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/x", &trackBody{Reader: bytes.NewReader(tc.body)})
			if tc.encoding != "" {
				r.Header.Set("Content-Encoding", tc.encoding)
			}

			body, err := RequestBody(r)
			if tc.wantErr {
				if err == nil {
					t.Fatal("RequestBody: expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("RequestBody: %v", err)
			}
			got, err := io.ReadAll(body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("body = %q, want %q", got, tc.want)
			}
			if err := body.Close(); err != nil {
				t.Errorf("close body: %v", err)
			}
			if tracked := r.Body.(*trackBody); tracked.closes != 1 {
				t.Errorf("underlying body closes = %d, want 1", tracked.closes)
			}
		})
	}
}
