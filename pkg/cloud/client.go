// Package cloud provides an HTTP client for talking to a Gameday
// cloud instance. It is the single place that owns the cloud base
// URL, the outbound http.Client, the authentication seam, and the
// per-feature wire contracts. Onsite components (and future cloud
// integrations) should construct a Client rather than issuing
// outbound requests directly.
package cloud

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// DefaultBaseURL is the canonical Gameday cloud instance. It is used
// when the GAMEDAY_CLOUD environment variable is not set.
const DefaultBaseURL = "https://gameday.gizmoplatform.org"

// defaultTimeout bounds every request made through the client.
const defaultTimeout = 10 * time.Second

// Error is returned when the cloud instance responds with a
// non-2xx status. Message carries the (trimmed, capped) response
// body so failures are actionable from the UI.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("cloud returned status %d: %s", e.Status, e.Message)
}

// NewErrorFromBody builds an Error from a non-2xx response body.
// When the body is a JSON object carrying an "error" field (the
// convention used by Gameday cloud endpoints), that field becomes the
// message; otherwise the trimmed raw body is used.
func NewErrorFromBody(resp *http.Response) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512))
	if err != nil {
		body = []byte("unreadable response body")
	}
	var parsed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error != "" {
		return &Error{Status: resp.StatusCode, Message: parsed.Error}
	}
	return &Error{Status: resp.StatusCode, Message: strings.TrimSpace(string(body))}
}

// Client is a thin HTTP client bound to one cloud instance.
type Client struct {
	base string
	http *http.Client
	auth Authenticator

	// compress selects whether request bodies are gzip-compressed,
	// see WithRequestCompression.
	compress bool
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL pins the cloud base URL, bypassing GAMEDAY_CLOUD.
func WithBaseURL(base string) Option {
	return func(c *Client) {
		c.base = strings.TrimRight(base, "/")
	}
}

// WithTimeout overrides the per-request timeout (default 10s).
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		c.http.Timeout = d
	}
}

// WithAuthenticator installs the credential provider applied to
// every outbound request.
func WithAuthenticator(a Authenticator) Option {
	return func(c *Client) {
		c.auth = a
	}
}

// WithBasicAuth installs an HTTP Basic authenticator, a convenience
// for WithAuthenticator(BasicAuth{...}).
func WithBasicAuth(username, password string) Option {
	return WithAuthenticator(BasicAuth{Username: username, Password: password})
}

// WithBearerToken installs a bearer token authenticator, a
// convenience for WithAuthenticator(BearerAuth{...}).
func WithBearerToken(token string) Option {
	return WithAuthenticator(BearerAuth{Token: token})
}

// WithRequestCompression controls whether request bodies are sent
// gzip-compressed with a Content-Encoding: gzip header. Compression
// is on by default: the payloads a Gameday site pushes (schedules and
// scorecards) are highly repetitive JSON and shrink by an order of
// magnitude. Gameday cloud endpoints accept compressed and
// uncompressed bodies alike, so this only needs turning off when the
// client talks to something that mangles Content-Encoding.
func WithRequestCompression(enabled bool) Option {
	return func(c *Client) {
		c.compress = enabled
	}
}

// New creates a Client for the cloud instance named by the
// GAMEDAY_CLOUD environment variable, or DefaultBaseURL when unset.
// When GAMEDAY_CLOUD_TOKEN is set and no authenticator option is
// given, the client authenticates every request with that bearer
// token. Options may override the base URL, timeout, and
// authenticator.
func New(opts ...Option) *Client {
	base := os.Getenv("GAMEDAY_CLOUD")
	if base == "" {
		base = DefaultBaseURL
	}
	c := &Client{
		base:     strings.TrimRight(base, "/"),
		http:     &http.Client{Timeout: defaultTimeout},
		compress: true,
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.auth == nil {
		if token := os.Getenv("GAMEDAY_CLOUD_TOKEN"); token != "" {
			c.auth = BearerAuth{Token: token}
		}
	}
	return c
}

// BaseURL returns the base URL the client targets, without a
// trailing slash.
func (c *Client) BaseURL() string {
	return c.base
}

// Do issues a request against the cloud instance and, when out is
// non-nil, decodes the JSON response body into it. Non-2xx statuses
// return a *Error; transport and context failures return the
// underlying error unchanged.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, out any) error {
	resp, err := c.do(ctx, method, path, query)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if out == nil {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// DoBytes issues a request against the cloud instance and returns
// the full response body. Unlike Do it is not limited to JSON and
// leaves the body untouched so callers can parse arbitrary payload
// types (for example a raw YAML file). Non-2xx statuses return a
// *Error; transport and context failures return the underlying error
// unchanged.
func (c *Client) DoBytes(ctx context.Context, method, path string, query url.Values) ([]byte, error) {
	resp, err := c.do(ctx, method, path, query)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// DoJSON issues a request against the cloud instance with a JSON
// request body and, when out is non-nil, decodes the JSON response
// body into it. A nil body sends no request body and no
// Content-Type header, matching Do; a non-nil body is compressed
// unless compression was turned off with WithRequestCompression.
// Non-2xx statuses return a *Error; transport and context failures
// return the underlying error unchanged.
func (c *Client) DoJSON(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	resp, err := c.doWithBody(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if out == nil {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// do builds, authorizes, and executes a request, returning the
// open response for 2xx statuses. The caller owns resp.Body.
func (c *Client) do(ctx context.Context, method, path string, query url.Values) (*http.Response, error) {
	return c.doWithBody(ctx, method, path, query, nil)
}

// doWithBody builds, authorizes, and executes a request, returning
// the open response for 2xx statuses. When body is non-nil it is
// marshaled to JSON and sent with a Content-Type header; unless
// request compression was turned off the marshaled JSON is sent
// gzip-compressed with a Content-Encoding: gzip header. The caller
// owns resp.Body.
func (c *Client) doWithBody(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}

	var reader io.Reader
	compressed := false
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		if c.compress {
			b, err = gzipBytes(b)
			if err != nil {
				return nil, err
			}
			compressed = true
		}
		reader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		if compressed {
			req.Header.Set("Content-Encoding", "gzip")
		}
	}

	if c.auth != nil {
		if err := c.auth.Apply(ctx, req); err != nil {
			return nil, err
		}
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		return nil, NewErrorFromBody(resp)
	}
	return resp, nil
}

// gzipBytes compresses data with the gzip codec. It is used for
// request bodies, which the cloud endpoints decompress when the
// request carries Content-Encoding: gzip.
func gzipBytes(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
