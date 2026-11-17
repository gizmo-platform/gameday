package web

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// gzipBody pairs a gzip-decompressing reader with the request body it
// wraps so both are released together.
type gzipBody struct {
	zr  *gzip.Reader
	raw io.ReadCloser
}

func (g *gzipBody) Read(p []byte) (int, error) { return g.zr.Read(p) }

func (g *gzipBody) Close() error {
	err := g.zr.Close()
	if cerr := g.raw.Close(); err == nil {
		err = cerr
	}
	return err
}

// RequestBody returns the reader handlers should read the request
// body from, transparently decompressing it when the client sent
// Content-Encoding: gzip (the pkg/cloud client compresses the payloads
// it pushes, which are highly repetitive JSON).
//
// An absent or "identity" encoding returns r.Body unchanged, so a
// client that sends plain JSON keeps working. Any other encoding, and
// a gzip stream that cannot be read, are returned as an error, which
// handlers report with 415 Unsupported Media Type.
//
// The returned reader must be closed by the caller.
func RequestBody(r *http.Request) (io.ReadCloser, error) {
	enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))
	switch enc {
	case "", "identity":
		return r.Body, nil
	case "gzip":
		if r.Body == nil {
			return nil, fmt.Errorf("gzip request body is empty")
		}
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, fmt.Errorf("reading gzip request body: %w", err)
		}
		return &gzipBody{zr: zr, raw: r.Body}, nil
	default:
		return nil, fmt.Errorf("unsupported Content-Encoding %q", enc)
	}
}
