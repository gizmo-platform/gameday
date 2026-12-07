package game

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func fieldFormBody(t *testing.T, m *Module, id string) string {
	t.Helper()
	req := httptest.NewRequest("GET", "/fields/"+id+"/edit", nil)
	rc := chi.NewRouteContext()
	if id != "" {
		rc.URLParams.Add("id", id)
	}
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
	rec := httptest.NewRecorder()
	m.uiViewFieldForm(rec, req)
	return rec.Body.String()
}

// TestFieldFormAddIsBlank: the add form (no ID) must not be prefilled with
// the first field.
func TestFieldFormAddIsBlank(t *testing.T) {
	m, d := newTestModule(t)
	if err := d.Raw().Create(&Field{Name: "Field 2"}).Error; err != nil {
		t.Fatal(err)
	}
	body := fieldFormBody(t, m, "")
	if strings.Contains(body, "Field 1") || strings.Contains(body, "Field 2") {
		t.Errorf("add form is prefilled:\n%s", body)
	}
	if !strings.Contains(body, `name="field_name"`) {
		t.Errorf("add form has no name input")
	}
}

func TestFieldFormEditLoadsThatField(t *testing.T) {
	m, d := newTestModule(t)
	f := Field{Name: "Field 2"}
	if err := d.Raw().Create(&f).Error; err != nil {
		t.Fatal(err)
	}
	if body := fieldFormBody(t, m, "2"); !strings.Contains(body, `value="Field 2"`) {
		t.Errorf("edit form for field 2 does not show Field 2:\n%s", body)
	}
}

func TestFieldFormEditMissingIsAnError(t *testing.T) {
	m, _ := newTestModule(t)
	body := fieldFormBody(t, m, "999")
	if !strings.Contains(body, "field 999 does not exist") {
		t.Errorf("missing field did not report an error:\n%s", body)
	}
	if strings.Contains(body, `name="field_name"`) {
		t.Errorf("missing field still rendered the form")
	}
}
