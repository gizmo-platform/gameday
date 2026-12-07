package team

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestDivisionsListInIDOrder: built-in divisions (low IDs) lead, whatever
// their names sort like.
func TestDivisionsListInIDOrder(t *testing.T) {
	m, d := newTestModule(t)
	for _, div := range []Division{{ID: 50, Name: "Aardvark"}, {ID: 20, Name: "Zebra"}} {
		if err := d.Raw().Create(&div).Error; err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/divisions", nil).WithContext(adminContext())
	m.Router().ServeHTTP(rec, req)
	body := rec.Body.String()
	open, zebra, aardvark := strings.Index(body, ">Open"), strings.Index(body, "Zebra"), strings.Index(body, "Aardvark")
	if open < 0 || zebra < 0 || aardvark < 0 || !(open < zebra && zebra < aardvark) {
		t.Errorf("order Open=%d Zebra=%d Aardvark=%d, want ascending ID order", open, zebra, aardvark)
	}
}

// TestPackingIsOnsiteOnly: the cloud serves no packing screens or nav.
func TestPackingIsOnsiteOnly(t *testing.T) {
	for scope, want := range map[string]int{"cloud": http.StatusNotFound, "onsite": http.StatusOK} {
		m, _ := newTestModuleScope(t, scope)
		rec := httptest.NewRecorder()
		m.Router().ServeHTTP(rec, httptest.NewRequest("GET", "/packing", nil).WithContext(adminContext()))
		if rec.Code != want {
			t.Errorf("%s: GET /packing = %d, want %d", scope, rec.Code, want)
		}
		hasNav := false
		for _, e := range m.NavList("/ui/mod/team") {
			for _, c := range e.Children {
				hasNav = hasNav || c.Text == "Packing"
			}
		}
		if hasNav != (scope == "onsite") {
			t.Errorf("%s: Packing nav = %v", scope, hasNav)
		}
	}
}
