package cloud

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// readBody reads a request body as sent by the client, decompressing
// it when the request carries Content-Encoding: gzip.
func readBody(t *testing.T, r *http.Request) []byte {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	if !strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		return raw
	}
	return mustGunzip(t, raw)
}

// mustGunzip decompresses a gzip stream.
func mustGunzip(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gzip stream unreadable: %v", err)
	}
	defer zr.Close()
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("decompress stream: %v", err)
	}
	return plain
}

func TestDoDecodesJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ping" {
			t.Errorf("path = %q, want /ping", r.URL.Path)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q, want application/json", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "n": 7})
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	var out struct {
		OK bool `json:"ok"`
		N  int  `json:"n"`
	}
	if err := c.Do(context.Background(), http.MethodGet, "/ping", nil, &out); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if !out.OK || out.N != 7 {
		t.Errorf("decoded = %+v, want ok=true n=7", out)
	}
}

func TestDoEncodesQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("region"); got != "New York" {
			t.Errorf("region = %q, want New York", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("null"))
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	query := map[string][]string{"region": {"New York"}}
	if err := c.Do(context.Background(), http.MethodGet, "/teams", query, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
}

func TestDoNon2xxReturnsCloudError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("  boom\n"))
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil)
	if err == nil {
		t.Fatal("Do: expected error, got nil")
	}
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("err = %T (%v), want *cloud.Error", err, err)
	}
	if ce.Status != http.StatusInternalServerError {
		t.Errorf("Status = %d, want 500", ce.Status)
	}
	if ce.Message != "boom" {
		t.Errorf("Message = %q, want boom", ce.Message)
	}
}

func TestDoNon2xxJSONErrorBodyIsParsed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "You do not have permission to access this resource."})
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil)
	if err == nil {
		t.Fatal("Do: expected error, got nil")
	}
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("err = %T (%v), want *cloud.Error", err, err)
	}
	if ce.Status != http.StatusForbidden {
		t.Errorf("Status = %d, want 403", ce.Status)
	}
	if ce.Message != "You do not have permission to access this resource." {
		t.Errorf("Message = %q, want the parsed JSON error field", ce.Message)
	}
}

func TestDoNetworkFailureIsNotCloudError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	server.Close()

	c := New(WithBaseURL(server.URL))
	err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil)
	if err == nil {
		t.Fatal("Do: expected error, got nil")
	}
	var ce *Error
	if errors.As(err, &ce) {
		t.Errorf("err = %v, want a transport error, not *cloud.Error", err)
	}
}

func TestNewUsesEnvBaseURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("null"))
	}))
	defer server.Close()

	t.Setenv("GAMEDAY_CLOUD", server.URL+"/")
	c := New()
	if got := c.BaseURL(); got != server.URL {
		t.Errorf("BaseURL() = %q, want %q", got, server.URL)
	}
}

func TestNewDefaultsToCanonicalCloud(t *testing.T) {
	t.Setenv("GAMEDAY_CLOUD", "")
	c := New()
	if got := c.BaseURL(); got != DefaultBaseURL {
		t.Errorf("BaseURL() = %q, want %q", got, DefaultBaseURL)
	}
}

func TestWithBaseURLTrimsTrailingSlash(t *testing.T) {
	c := New(WithBaseURL("http://example.test/"))
	if got := c.BaseURL(); got != "http://example.test" {
		t.Errorf("BaseURL() = %q, want http://example.test", got)
	}
}

func TestBasicAuthSetsHeader(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("null"))
	}))
	defer server.Close()

	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:secret"))
	c := New(WithBaseURL(server.URL), WithBasicAuth("user", "secret"))
	if err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotAuth != want {
		t.Errorf("Authorization = %q, want %q", gotAuth, want)
	}
}

func TestBearerTokenSetsHeader(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("null"))
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL), WithBearerToken("tok-123"))
	if err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotAuth != "Bearer tok-123" {
		t.Errorf("Authorization = %q, want Bearer tok-123", gotAuth)
	}
}

func TestNewUsesEnvBearerToken(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("null"))
	}))
	defer server.Close()

	t.Setenv("GAMEDAY_CLOUD_TOKEN", "env-tok")
	c := New(WithBaseURL(server.URL))
	if err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotAuth != "Bearer env-tok" {
		t.Errorf("Authorization = %q, want Bearer env-tok", gotAuth)
	}
}

func TestExplicitAuthenticatorOverridesEnvToken(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("null"))
	}))
	defer server.Close()

	t.Setenv("GAMEDAY_CLOUD_TOKEN", "env-tok")
	c := New(WithBaseURL(server.URL), WithBearerToken("opt-tok"))
	if err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotAuth != "Bearer opt-tok" {
		t.Errorf("Authorization = %q, want Bearer opt-tok", gotAuth)
	}
}

func TestUnauthenticatedClientSendsNoAuthHeader(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("null"))
	}))
	defer server.Close()

	t.Setenv("GAMEDAY_CLOUD_TOKEN", "")
	c := New(WithBaseURL(server.URL))
	if err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if gotAuth != "" {
		t.Errorf("Authorization = %q, want empty", gotAuth)
	}
}

func TestGetGameFileRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != gameSetupPath {
			t.Errorf("path = %q, want %s", r.URL.Path, gameSetupPath)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q, want application/json", got)
		}
		w.Header().Set("Content-Type", "text/yaml")
		_, _ = w.Write([]byte("Field:\n  Positions:\n    - ID: 1\n      Name: red\n"))
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	body, err := c.GetGameFile(context.Background())
	if err != nil {
		t.Fatalf("GetGameFile: %v", err)
	}
	want := "Field:\n  Positions:\n    - ID: 1\n      Name: red\n"
	if string(body) != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

func TestGetGameFileNon2xxReturnsCloudError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("no game file"))
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	_, err := c.GetGameFile(context.Background())
	if err == nil {
		t.Fatal("GetGameFile: expected error, got nil")
	}
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("err = %T (%v), want *cloud.Error", err, err)
	}
	if ce.Status != http.StatusNotFound {
		t.Errorf("Status = %d, want 404", ce.Status)
	}
	if ce.Message != "no game file" {
		t.Errorf("Message = %q, want no game file", ce.Message)
	}
}

func TestGetRegionsRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != teamRegionsPath {
			t.Errorf("path = %q, want %s", r.URL.Path, teamRegionsPath)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]RegionInfo{
			{Name: "North", TeamCount: 3},
			{Name: "South", TeamCount: 0},
		})
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	regions, err := c.GetRegions(context.Background())
	if err != nil {
		t.Fatalf("GetRegions: %v", err)
	}
	if len(regions) != 2 {
		t.Fatalf("len(regions) = %d, want 2", len(regions))
	}
	if regions[0].Name != "North" || regions[0].TeamCount != 3 {
		t.Errorf("regions[0] = %+v, want North/3", regions[0])
	}
	if regions[1].Name != "South" || regions[1].TeamCount != 0 {
		t.Errorf("regions[1] = %+v, want South/0", regions[1])
	}
}

func TestGetRegionTeamsRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != teamTeamsPath {
			t.Errorf("path = %q, want %s", r.URL.Path, teamTeamsPath)
		}
		if got := r.URL.Query().Get("region"); got != "North" {
			t.Errorf("region = %q, want North", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]TeamInfo{
			{Number: 1, Name: "Alpha", Division: "Open", Region: "North"},
		})
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	teams, err := c.GetRegionTeams(context.Background(), "North")
	if err != nil {
		t.Fatalf("GetRegionTeams: %v", err)
	}
	if len(teams) != 1 {
		t.Fatalf("len(teams) = %d, want 1", len(teams))
	}
	want := TeamInfo{Number: 1, Name: "Alpha", Division: "Open", Region: "North"}
	if teams[0] != want {
		t.Errorf("teams[0] = %+v, want %+v", teams[0], want)
	}
}

func TestDoJSONRoundTrip(t *testing.T) {
	var gotPath, gotMethod, gotContentType string
	var gotBody []ContestPlacement
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotContentType = r.Header.Get("Content-Type")
		if err := json.Unmarshal(readBody(t, r), &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int{"stored": 1})
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	body := []ContestPlacement{{
		Round: 1, Match: 1, PhaseID: 1, TeamID: 1, TeamName: "Team 1",
		FieldID: 1, PositionID: 1, State: 4, Score: 42,
		Values: []ContestScorecardValue{{Element: "widgets_fabricated", Value: 5}},
	}}
	var out struct {
		Stored int `json:"stored"`
	}
	if err := c.DoJSON(context.Background(), http.MethodPost, "/x", nil, body, &out); err != nil {
		t.Fatalf("DoJSON: %v", err)
	}
	if gotPath != "/x" || gotMethod != http.MethodPost {
		t.Errorf("request = %s %s, want POST /x", gotMethod, gotPath)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if len(gotBody) != 1 {
		t.Fatalf("request body = %d placements, want 1", len(gotBody))
	}
	got := gotBody[0]
	want := body[0]
	if got.Round != want.Round || got.Match != want.Match || got.PhaseID != want.PhaseID ||
		got.TeamID != want.TeamID || got.TeamName != want.TeamName || got.FieldID != want.FieldID ||
		got.PositionID != want.PositionID || got.State != want.State || got.Score != want.Score {
		t.Errorf("request body = %+v, want %+v", got, want)
	}
	if len(got.Values) != 1 || got.Values[0] != want.Values[0] {
		t.Errorf("request values = %+v, want %+v", got.Values, want.Values)
	}
	if out.Stored != 1 {
		t.Errorf("decoded = %+v, want stored=1", out)
	}
}

func TestDoJSONNilBodySendsNoContentType(t *testing.T) {
	var gotContentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		_, _ = w.Write([]byte("null"))
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	if err := c.DoJSON(context.Background(), http.MethodPost, "/x", nil, nil, nil); err != nil {
		t.Fatalf("DoJSON: %v", err)
	}
	if gotContentType != "" {
		t.Errorf("Content-Type = %q, want empty", gotContentType)
	}
}

func TestPushContestDataRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != contestScoresPath(7) {
			t.Errorf("path = %q, want %s", r.URL.Path, contestScoresPath(7))
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		var placements []ContestPlacement
		if err := json.Unmarshal(readBody(t, r), &placements); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if len(placements) != 1 || placements[0].TeamName != "Team 1" {
			t.Errorf("placements = %+v, want one Team 1", placements)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int{"stored": 1})
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	err := c.PushContestData(context.Background(), 7, []ContestPlacement{{TeamName: "Team 1", Score: 42}})
	if err != nil {
		t.Fatalf("PushContestData: %v", err)
	}
}

// TestDoJSONSendsGzipBody verifies that a request body is sent
// gzip-compressed with a Content-Encoding: gzip header, that the
// compressed stream decompresses back to the marshaled JSON, and that
// compression actually shrinks the repetitive payload a push carries.
func TestDoJSONSendsGzipBody(t *testing.T) {
	var gotEncoding, gotContentType string
	var raw, plain []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEncoding = r.Header.Get("Content-Encoding")
		gotContentType = r.Header.Get("Content-Type")
		var err error
		raw, err = io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	body := make([]ContestPlacement, 0, 200)
	for i := 0; i < 200; i++ {
		body = append(body, ContestPlacement{
			Round: i/4 + 1, Match: i + 1, PhaseID: 1,
			TeamID: uint(i%20) + 1, TeamName: fmt.Sprintf("Team %d", i%20+1),
			FieldID: 1, FieldName: "Field 1", PositionID: 1,
			State: 4, Score: i,
			Values: []ContestScorecardValue{{Element: "widgets_fabricated", Value: i % 7}},
		})
	}

	c := New(WithBaseURL(server.URL))
	if err := c.DoJSON(context.Background(), http.MethodPost, "/x", nil, body, nil); err != nil {
		t.Fatalf("DoJSON: %v", err)
	}

	if gotEncoding != "gzip" {
		t.Errorf("Content-Encoding = %q, want gzip", gotEncoding)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if len(raw) < 2 || raw[0] != 0x1f || raw[1] != 0x8b {
		t.Fatalf("request body is not a gzip stream: %q", firstBytes(raw))
	}
	plain = mustGunzip(t, raw)
	var got []ContestPlacement
	if err := json.Unmarshal(plain, &got); err != nil {
		t.Fatalf("decompressed body is not the pushed JSON: %v", err)
	}
	if len(got) != len(body) || got[199].TeamName != body[199].TeamName {
		t.Errorf("decompressed payload = %d placements, want %d", len(got), len(body))
	}
	if len(raw) >= len(plain) {
		t.Errorf("compressed body = %d bytes, uncompressed = %d, want smaller", len(raw), len(plain))
	}
}

// TestWithRequestCompressionDisabled verifies that turning compression
// off sends the plain JSON body with no Content-Encoding header.
func TestWithRequestCompressionDisabled(t *testing.T) {
	var gotEncoding string
	var gotBody []ContestPlacement
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEncoding = r.Header.Get("Content-Encoding")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL), WithRequestCompression(false))
	err := c.PushContestData(context.Background(), 7, []ContestPlacement{{TeamName: "Team 1", Score: 42}})
	if err != nil {
		t.Fatalf("PushContestData: %v", err)
	}
	if gotEncoding != "" {
		t.Errorf("Content-Encoding = %q, want empty", gotEncoding)
	}
	if len(gotBody) != 1 || gotBody[0].TeamName != "Team 1" || gotBody[0].Score != 42 {
		t.Errorf("placements = %+v, want one Team 1 with score 42", gotBody)
	}
}

// firstBytes renders up to eight bytes of a payload for an error
// message.
func firstBytes(b []byte) string {
	if len(b) > 8 {
		b = b[:8]
	}
	return fmt.Sprintf("% x", b)
}

func TestGetContestsRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != contestContestsPath {
			t.Errorf("path = %q, want %s", r.URL.Path, contestContestsPath)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]ContestInfo{
			{ID: 3, Name: "Winter FFA", Region: "North"},
		})
	}))
	defer server.Close()

	c := New(WithBaseURL(server.URL))
	contests, err := c.GetContests(context.Background())
	if err != nil {
		t.Fatalf("GetContests: %v", err)
	}
	if len(contests) != 1 {
		t.Fatalf("len(contests) = %d, want 1", len(contests))
	}
	want := ContestInfo{ID: 3, Name: "Winter FFA", Region: "North"}
	if contests[0] != want {
		t.Errorf("contests[0] = %+v, want %+v", contests[0], want)
	}
}

// TestContestPlacementPhaseNameWire verifies the phase name travels as
// phase_name and is left off the wire when empty, so an older cloud
// sees exactly the payload it always did.
func TestContestPlacementPhaseNameWire(t *testing.T) {
	named, err := json.Marshal(ContestPlacement{PhaseID: 1, PhaseName: "Showcase"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(named), `"phase_name":"Showcase"`) {
		t.Errorf("payload %s missing phase_name", named)
	}
	var back ContestPlacement
	if err := json.Unmarshal(named, &back); err != nil || back.PhaseName != "Showcase" {
		t.Errorf("round trip = %+v (%v), want PhaseName Showcase", back, err)
	}

	unnamed, err := json.Marshal(ContestPlacement{PhaseID: 1})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(unnamed), "phase_name") {
		t.Errorf("payload %s carries phase_name with no name set", unnamed)
	}
}
