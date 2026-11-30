package game

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestPlateMode(t *testing.T) {
	cases := []struct {
		query string
		want  string
	}{
		{"", plateModeKeyed},
		{"bg=black", plateModeKeyed},
		{"bg=transparent", plateModeTransparent},
		{"bg=Transparent", plateModeTransparent},
		{"matte=1", plateModeMatte},
		{"matte=true", plateModeMatte},
		{"matte=0", plateModeKeyed},
		{"matte=1&bg=transparent", plateModeMatte},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/plate?"+c.query, nil)
		if got := plateMode(r); got != c.want {
			t.Errorf("plateMode(%q) = %q, want %q", c.query, got, c.want)
		}
	}
}

// TestPlatePagesRenderModes verifies every plate kind renders its mode
// class, carries the shared mode rules, and lines its polling up on the
// wall clock so a fill and its matte change together.
func TestPlatePagesRenderModes(t *testing.T) {
	m, _, field, _ := seedPlateMatch(t)
	pages := map[string]string{
		"field": "/ui/mod/game/plates/field/" + strconv.FormatUint(uint64(field.ID), 10),
		"match": "/ui/mod/game/plates/match",
		"queue": "/ui/mod/game/plates/queue/1",
	}
	for kind, base := range pages {
		for query, class := range map[string]string{
			"":                        "plate-mode-keyed",
			"?bg=transparent":         "plate-mode-transparent",
			"?matte=1":                "plate-mode-matte",
			"?matte=1&bg=transparent": "plate-mode-matte",
		} {
			code, body, _ := routerReq(t, m, nil, http.MethodGet, base+query, "")
			if code != http.StatusOK {
				t.Fatalf("%s%s = %d", kind, query, code)
			}
			if !strings.Contains(body, `<html lang="en" class="`+class+`">`) {
				t.Errorf("%s%s: missing html class %q", kind, query, class)
			}
		}

		_, body, _ := routerReq(t, m, nil, http.MethodGet, base, "")
		trans := strings.Join(plateDeclarations(t, body, "html.plate-mode-transparent body"), "")
		if !strings.Contains(trans, "background: transparent") {
			t.Errorf("%s: transparent rule = %q", kind, trans)
		}
		text := strings.Join(plateDeclarations(t, body, "html.plate-mode-matte body *"), "")
		if !strings.Contains(text, "color: #fff !important") {
			t.Errorf("%s: matte text rule = %q", kind, text)
		}
		solid := strings.Join(plateDeclarations(t, body, "html.plate-mode-matte .plate-solid"), "")
		if !strings.Contains(solid, "background-color: #fff !important") {
			t.Errorf("%s: matte solid rule = %q", kind, solid)
		}
		if !strings.Contains(body, "setTimeout(poll, nextPoll())") || strings.Contains(body, "setTimeout(poll, POLL_MS)") {
			t.Errorf("%s: polling is not aligned to the wall clock", kind)
		}
	}
}

// TestPlateSolidBoxes verifies the position boxes are marked solid both
// when the server paints them and when the poll re-renders them, so the
// matte never leaves a hole where black text sits on a box.
func TestPlateSolidBoxes(t *testing.T) {
	m, _, field, _ := seedPlateMatch(t)
	for url, wants := range map[string][]string{
		"/ui/mod/game/plates/field/" + strconv.FormatUint(uint64(field.ID), 10): {
			`<div class="plate-segment plate-solid" style=`, `el("plate-segment plate-solid")`,
		},
		"/ui/mod/game/plates/queue/1": {
			`<div class="queue-segment plate-solid" style=`, `el("queue-segment plate-solid")`,
		},
	} {
		_, body, _ := routerReq(t, m, nil, http.MethodGet, url+"?matte=1", "")
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s missing %q", url, want)
			}
		}
	}
}

func TestPlatesIndexModeLinks(t *testing.T) {
	m, _, field, _ := seedPlateMatch(t)
	_, body, _ := routerReq(t, m, nil, http.MethodGet, "/ui/mod/game/plates", "")
	for _, base := range []string{
		"/ui/mod/game/plates/match",
		"/ui/mod/game/plates/queue/1",
		"/ui/mod/game/plates/field/" + strconv.FormatUint(uint64(field.ID), 10),
	} {
		for _, suffix := range []string{`"`, `?bg=transparent"`, `?matte=1"`} {
			if !strings.Contains(body, `href="`+base+suffix) {
				t.Errorf("plates index missing link %s%s", base, suffix)
			}
		}
	}
}
