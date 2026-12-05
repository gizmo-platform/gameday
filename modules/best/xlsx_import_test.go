package best

// Every name here is invented: real roster workbooks list students and
// never belong in the repository.

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// teamSheet is the cells of a roster sheet; each driver is
// {number, last, first}.
func teamSheet(teamNumber string, drivers ...[3]string) map[string]string {
	c := map[string]string{"B7": teamNumber, "A10": "Driver Number", "B10": "Last Name", "C10": "First Name"}
	for i, d := range drivers {
		for j, col := range []string{"A", "B", "C"} {
			c[fmt.Sprintf("%s%d", col, 11+i)] = d[j]
		}
	}
	return c
}

// workbook builds a minimal XLSX.  Column A is written as numeric
// literals, B as shared strings and C as inline strings, so all three
// cell kinds are read.
func workbook(t *testing.T, sheets ...map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, body string) {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	var list, rels, shared strings.Builder
	n := 0
	for i, cells := range sheets {
		fmt.Fprintf(&list, `<sheet name="S%d" sheetId="%d" r:id="r%d"/>`, i+1, i+1, i+1)
		fmt.Fprintf(&rels, `<Relationship Id="r%d" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
		var body strings.Builder
		for ref, v := range cells {
			switch {
			case ref[0] == 'A' && ref != "A10":
				fmt.Fprintf(&body, `<c r="%s"><v>%s</v></c>`, ref, v)
			case ref[0] == 'C':
				fmt.Fprintf(&body, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, v)
			default:
				fmt.Fprintf(&body, `<c r="%s" t="s"><v>%d</v></c>`, ref, n)
				fmt.Fprintf(&shared, `<si><r><t>%s</t></r></si>`, v)
				n++
			}
		}
		put(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), "<worksheet><sheetData><row>"+body.String()+"</row></sheetData></worksheet>")
	}
	put("xl/workbook.xml", `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`+list.String()+`</sheets></workbook>`)
	put("xl/_rels/workbook.xml.rels", "<Relationships>"+rels.String()+"</Relationships>")
	put("xl/sharedStrings.xml", "<sst>"+shared.String()+"</sst>")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func upload(t *testing.T, m *Module, data []byte) string {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	f, err := mw.CreateFormFile("roster_file", "r.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	f.Write(data)
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/drivers/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	m.Router().ServeHTTP(w, req.WithContext(grantContext(PermissionDrivers)))
	return w.Body.String()
}

func applyImport(t *testing.T, m *Module, names ...string) string {
	t.Helper()
	w := serve(t, m, grantContext(PermissionDrivers), http.MethodPost, "/drivers/import/apply",
		url.Values{"team": {"42"}, "name_42": names})
	return w.Body.String()
}

func rosterNames(ds []TeamDriver) string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Name)
	}
	return strings.Join(out, ",")
}

func TestParseRosterSheet(t *testing.T) {
	parse := func(cells map[string]string) importRoster {
		t.Helper()
		sheets, err := readXLSX(workbook(t, cells))
		if err != nil {
			t.Fatalf("readXLSX: %v", err)
		}
		return parseRosterSheet(sheets[0])
	}

	got := parse(teamSheet("#0042", [3]string{"2", "vance", "Bea"}, [3]string{"1", "Ortega Ruiz", "Al"}, [3]string{"3", "", "Cy"}))
	if got.TeamNumber != 42 || strings.Join(got.Names, ",") != "Al O.,Bea V.,Cy" || len(got.Warnings) != 0 || got.Error != "" {
		t.Errorf("out-of-order sheet = %+v", got)
	}

	for _, numbers := range [][3]string{{"1", "1", "2"}, {"1", "2", "4"}, {"1", "x", "3"}} {
		got = parse(teamSheet("#0042",
			[3]string{numbers[0], "Ash", "Al"}, [3]string{numbers[1], "Birch", "Bea"}, [3]string{numbers[2], "Cole", "Cy"}))
		if strings.Join(got.Names, ",") != "Al A.,Bea B.,Cy C." || len(got.Warnings) != 1 {
			t.Errorf("numbers %v = %+v, want row order with a warning", numbers, got)
		}
	}

	var many [][3]string
	for i := 1; i <= maxDrivers+1; i++ {
		many = append(many, [3]string{fmt.Sprint(i), "Ash", "Al"})
	}
	noHeader := teamSheet("#0042", [3]string{"1", "Ash", "Al"})
	delete(noHeader, "B10")
	for want, cells := range map[string]map[string]string{
		"header":      noHeader,
		"team number": teamSheet("none", [3]string{"1", "Ash", "Al"}),
		"no drivers":  teamSheet("#0042"),
		"at most":     teamSheet("#0042", many...),
	} {
		if got := parse(cells); !strings.Contains(got.Error, want) {
			t.Errorf("error = %q, want it to mention %q", got.Error, want)
		}
	}

	if _, err := readXLSX([]byte("not a zip")); err == nil {
		t.Error("a non-zip upload was accepted")
	}
}

func TestImportPreviewWritesNothing(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	one := [3]string{"1", "Ashgrove", "Al"}

	body := upload(t, m, workbook(t, teamSheet("#0042", one), teamSheet("#0999", one)))
	assertBody(t, body, "Al A.", `name="name_42"`, "S2: no team has this number", "Import 1 team")
	if strings.Contains(body, "Ashgrove") {
		t.Error("the full last name reached the preview")
	}
	var n int64
	d.Model(&TeamDriver{}).Where("team_id = ?", tm.ID).Count(&n)
	if n != 0 {
		t.Errorf("preview stored %d rows", n)
	}

	body = upload(t, m, workbook(t, teamSheet("#0042", one), teamSheet("#0042", one)))
	assertBody(t, body, "listed more than once", "Nothing in this workbook")
	assertBody(t, upload(t, m, []byte("junk")), "not an XLSX workbook")
}

func TestImportApply(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)

	for range 2 {
		assertBody(t, applyImport(t, m, "Al A.", "Bea B.", "Cy C."), "Imported 1 team roster")
		if got := rosterNames(driversOf(t, m, tm.ID)); got != "Al A.,Bea B.,Cy C." {
			t.Fatalf("roster = %q", got)
		}
	}
	assertBody(t, applyImport(t, m), "needs 1 to 10 drivers")

	if w := serve(t, m, grantContext(), http.MethodGet, "/drivers/import", nil); w.Code != http.StatusForbidden {
		t.Errorf("ungranted GET = %d, want 403", w.Code)
	}
	off, _ := newTestModuleDrivers(t, false)
	if w := serve(t, off, grantContext(PermissionAdmin), http.MethodGet, "/drivers/import", nil); w.Code != http.StatusNotFound {
		t.Errorf("GET with the beta off = %d, want 404", w.Code)
	}
}

// TestImportMidEvent verifies a resize during play keeps played matches
// on the drivers who drove them.
func TestImportMidEvent(t *testing.T) {
	m, d := newTestModule(t)
	tm := teamByNumber(t, d)
	seedRotation(t, d, tm.ID, 7, 14) // #3 due
	nameDrivers(t, m, tm.ID)

	if err := m.applyImportRoster(context.Background(), tm.ID, []string{"U", "V", "W", "X", "Y", "Z"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	wantDriver(t, tm.ID, 6, 2, "Bo")
	wantDriver(t, tm.ID, 7, 3, "W")
	wantDriver(t, tm.ID, 10, 6, "Z")
}
