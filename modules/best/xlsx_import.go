package best

// Temporary importer for the 2026 XLSX driver rosters.  The format is
// used for one event only; a cloud roster replaces it next season.  To
// remove it: delete this file, its test and drivers_import.p2, then the
// import routes in mountDrivers and the button on drivers.p2.
//
// The sheets list students.  Only a first name and last initial are
// kept: full last names and gender are dropped while parsing, and the
// uploaded file is never stored.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flosch/pongo2/v6"
	"gorm.io/gorm"

	"github.com/gizmo-platform/gameday/modules/team"
)

const (
	// maxXLSXUpload bounds the upload, and maxXLSXPart each part once
	// decompressed, so a small zip cannot expand without limit.
	maxXLSXUpload = 5 << 20
	maxXLSXPart   = 4 << 20
	maxXLSXSheets = 500

	// Sheet layout: team number in B7, column headers in row 10,
	// drivers from row 11.
	xlsxTeamCell  = "B7"
	xlsxHeaderRow = 10
	xlsxLastRow   = 200
)

// xlsxSheet is one worksheet's non-empty cells, keyed by reference.
type xlsxSheet struct {
	Name  string
	Cells map[string]string
}

// xlsxText is a shared or inline string: plain, or rich text runs.
type xlsxText struct {
	T string `xml:"t"`
	R []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (t xlsxText) String() string {
	s := t.T
	for _, r := range t.R {
		s += r.T
	}
	return s
}

// readXLSX returns a workbook's sheets in workbook order.  It reads
// only what the roster layout needs: string and literal cell values.
func readXLSX(data []byte) ([]xlsxSheet, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("the file is not an XLSX workbook")
	}
	decode := func(name string, v any) error {
		f, err := zr.Open(name)
		if err != nil {
			return fmt.Errorf("the workbook has no %s: %w", name, err)
		}
		defer f.Close()
		if err := xml.NewDecoder(io.LimitReader(f, maxXLSXPart)).Decode(v); err != nil {
			return fmt.Errorf("reading %s: %w", name, err)
		}
		return nil
	}

	var book struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := decode("xl/workbook.xml", &book); err != nil {
		return nil, err
	}
	if len(book.Sheets) > maxXLSXSheets {
		return nil, fmt.Errorf("the workbook has more than %d sheets", maxXLSXSheets)
	}
	var rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := decode("xl/_rels/workbook.xml.rels", &rels); err != nil {
		return nil, err
	}
	targets := make(map[string]string, len(rels.Rels))
	for _, r := range rels.Rels {
		t := strings.TrimPrefix(r.Target, "/")
		if !strings.HasPrefix(t, "xl/") {
			t = "xl/" + t
		}
		targets[r.ID] = t
	}

	// A workbook with no text cells has no shared string table.
	var shared struct {
		Items []xlsxText `xml:"si"`
	}
	if err := decode("xl/sharedStrings.xml", &shared); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	out := make([]xlsxSheet, 0, len(book.Sheets))
	for _, s := range book.Sheets {
		var ws struct {
			Cells []struct {
				Ref    string   `xml:"r,attr"`
				Type   string   `xml:"t,attr"`
				Value  string   `xml:"v"`
				Inline xlsxText `xml:"is"`
			} `xml:"sheetData>row>c"`
		}
		if err := decode(targets[s.RID], &ws); err != nil {
			return nil, err
		}
		sheet := xlsxSheet{Name: s.Name, Cells: make(map[string]string, len(ws.Cells))}
		for _, c := range ws.Cells {
			v := c.Value
			switch c.Type {
			case "s":
				i, err := strconv.Atoi(v)
				if err != nil || i < 0 || i >= len(shared.Items) {
					return nil, fmt.Errorf("sheet %q cell %s has a bad string reference", s.Name, c.Ref)
				}
				v = shared.Items[i].String()
			case "inlineStr":
				v = c.Inline.String()
			}
			if v = strings.TrimSpace(v); v != "" {
				sheet.Cells[c.Ref] = v
			}
		}
		out = append(out, sheet)
	}
	return out, nil
}

// importRoster is one team's roster as read from the workbook, or as
// posted back from the preview.  Names are in roster order, so
// Names[i] is driver #i+1.
type importRoster struct {
	Sheet      string
	TeamNumber int
	Team       team.Team
	Names      []string
	Warnings   []string
	// Error says why the team is skipped (preview) or was not written
	// (apply).
	Error string
}

// Drivers pairs each name with its number for display.
func (r importRoster) Drivers() []TeamDriver {
	out := make([]TeamDriver, 0, len(r.Names))
	for i, n := range r.Names {
		out = append(out, TeamDriver{Number: i + 1, Name: n})
	}
	return out
}

// shortDriverName is "First L.", using whatever part was supplied.
func shortDriverName(first, last string) string {
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)
	initial := ""
	if last != "" {
		r, _ := utf8.DecodeRuneInString(last)
		initial = string(unicode.ToUpper(r)) + "."
	}
	return cleanDriverName(strings.TrimSpace(first + " " + initial))
}

// wholeNumber parses a cell holding a whole number, with or without a
// leading "#".
func wholeNumber(s string) (int, bool) {
	f, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(s), "#"), 64)
	if err != nil || f < 1 || f > math.MaxInt32 || f != math.Trunc(f) {
		return 0, false
	}
	return int(f), true
}

// parseRosterSheet reads one team's sheet.  Driver numbers that are
// exactly 1..N are honoured; anything else is renumbered by row order,
// with a warning since the numbers must match the wristbands.
func parseRosterSheet(s xlsxSheet) importRoster {
	out := importRoster{Sheet: s.Name}
	cell := func(col string, row int) string { return s.Cells[col+strconv.Itoa(row)] }

	if !strings.EqualFold(cell("A", xlsxHeaderRow), "Driver Number") ||
		!strings.EqualFold(cell("B", xlsxHeaderRow), "Last Name") ||
		!strings.EqualFold(cell("C", xlsxHeaderRow), "First Name") {
		out.Error = "row 10 is not the Driver Number, Last Name, First Name header"
		return out
	}
	n, ok := wholeNumber(s.Cells[xlsxTeamCell])
	if !ok {
		out.Error = "cell B7 is not a team number"
		return out
	}
	out.TeamNumber = n

	var numbers, names []string
	for row := xlsxHeaderRow + 1; row <= xlsxLastRow; row++ {
		num, last, first := cell("A", row), cell("B", row), cell("C", row)
		if num == "" && last == "" && first == "" {
			break
		}
		numbers = append(numbers, num)
		names = append(names, shortDriverName(first, last))
	}
	switch {
	case len(names) == 0:
		out.Error = "no drivers listed"
		return out
	case len(names) > maxDrivers:
		out.Error = fmt.Sprintf("%d drivers listed, at most %d allowed", len(names), maxDrivers)
		return out
	}

	ordered := make([]string, len(names))
	seen := make([]bool, len(names))
	for i, raw := range numbers {
		k, ok := wholeNumber(raw)
		if !ok || k > len(names) || seen[k-1] {
			out.Names = names
			out.Warnings = append(out.Warnings, fmt.Sprintf(
				"driver numbers %s are not 1 to %d, so drivers were renumbered by row order: check their wristbands",
				strings.Join(numbers, ", "), len(names)))
			return out
		}
		seen[k-1] = true
		ordered[k-1] = names[i]
	}
	out.Names = ordered
	return out
}

// resolveImportTeams attaches each roster's team, marking the ones that
// cannot be written: unknown or disabled teams, and a team listed more
// than once.
func (m *Module) resolveImportTeams(ctx context.Context, rosters []importRoster) error {
	teams, err := gorm.G[team.Team](m.db.DB).Find(ctx)
	if err != nil {
		return err
	}
	byNumber := make(map[int]team.Team, len(teams))
	for _, t := range teams {
		byNumber[int(t.Number)] = t
	}
	listed := make(map[int]int)
	for _, r := range rosters {
		listed[r.TeamNumber]++
	}
	for i := range rosters {
		r := &rosters[i]
		if r.Error != "" {
			continue
		}
		t, ok := byNumber[r.TeamNumber]
		r.Team = t
		switch {
		case listed[r.TeamNumber] > 1:
			r.Error = "this team is listed more than once"
		case !ok:
			r.Error = "no team has this number"
		case t.Disabled:
			r.Error = "the team is disabled"
		default:
			ds, err := m.teamDrivers(ctx, t.ID)
			if err != nil {
				return err
			}
			if len(inactiveOf(ds)) > 0 {
				r.Warnings = append(r.Warnings, "the team has deactivated drivers, who stay deactivated")
			}
		}
	}
	return nil
}

// applyImportRoster makes a team's roster the imported one, effective
// now.  Names are set inside the roster edit so that a rotation anchor
// snapshots them along with the numbers.
func (m *Module) applyImportRoster(ctx context.Context, teamID uint, names []string) error {
	slots, err := m.rotationSlots(ctx, teamID)
	if err != nil {
		return err
	}
	now, err := m.rotationNow(ctx, teamID)
	if err != nil {
		return err
	}
	resize := countEdit(ctx, teamID, len(names))
	err = m.editRoster(ctx, teamID, now, func(tx *gorm.DB, rows []TeamDriver) error {
		if err := resize(tx, rows); err != nil {
			return err
		}
		for i, name := range names {
			if err := tx.WithContext(ctx).Model(&TeamDriver{}).
				Where("team_id = ? AND number = ?", teamID, i+1).
				Update("name", cleanDriverName(name)).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return explainEdit(err, slots)
	}
	return nil
}

func (m *Module) renderDriverImport(w http.ResponseWriter, r *http.Request, ctx pongo2.Context) {
	ctx["backList"] = path.Join(m.basePath, "drivers")
	ctx["importPath"] = path.Join(m.basePath, "drivers", "import")
	m.ws.DoTemplate(w, r, "views/best/drivers_import.p2", ctx)
}

func (m *Module) uiViewDriversImport(w http.ResponseWriter, r *http.Request) {
	m.renderDriverImport(w, r, pongo2.Context{})
}

// uiViewDriversImportPreview parses an upload and shows what applying
// it would do.  It writes nothing.
func (m *Module) uiViewDriversImportPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxXLSXUpload)
	fail := func(err error) {
		m.renderDriverImport(w, r, pongo2.Context{"error": err})
	}
	f, _, err := r.FormFile("roster_file")
	if err != nil {
		fail(fmt.Errorf("no workbook was uploaded: %w", err))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		fail(err)
		return
	}
	sheets, err := readXLSX(data)
	if err != nil {
		fail(err)
		return
	}
	rosters := make([]importRoster, 0, len(sheets))
	for _, s := range sheets {
		rosters = append(rosters, parseRosterSheet(s))
	}
	if err := m.resolveImportTeams(r.Context(), rosters); err != nil {
		m.internalError(w, r, err)
		return
	}

	var ready, skipped []importRoster
	for _, ro := range rosters {
		if ro.Error != "" {
			skipped = append(skipped, ro)
		} else {
			ready = append(ready, ro)
		}
	}
	m.renderDriverImport(w, r, pongo2.Context{
		"preview": true,
		"ready":   ready,
		"skipped": skipped,
	})
}

// uiViewDriversImportApply writes the rosters posted back from the
// preview: "team" lists the team numbers and "name_<number>" each
// team's names in roster order.  Each team is its own transaction, so
// one refusal does not stop the others.
func (m *Module) uiViewDriversImportApply(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, maxXLSXUpload)
	if err := r.ParseForm(); err != nil {
		m.internalError(w, r, err)
		return
	}
	var rosters []importRoster
	for _, raw := range r.PostForm["team"] {
		n, ok := wholeNumber(raw)
		if !ok {
			m.internalError(w, r, fmt.Errorf("%q is not a team number", raw))
			return
		}
		ro := importRoster{TeamNumber: n, Names: r.PostForm["name_"+strconv.Itoa(n)]}
		if len(ro.Names) < minDrivers || len(ro.Names) > maxDrivers {
			ro.Error = fmt.Sprintf("a roster needs %d to %d drivers", minDrivers, maxDrivers)
		}
		rosters = append(rosters, ro)
	}
	if err := m.resolveImportTeams(ctx, rosters); err != nil {
		m.internalError(w, r, err)
		return
	}

	var done, failed []importRoster
	for _, ro := range rosters {
		if ro.Error == "" {
			if err := m.applyImportRoster(ctx, ro.Team.ID, ro.Names); err != nil {
				ro.Error = err.Error()
			}
		}
		if ro.Error != "" {
			failed = append(failed, ro)
		} else {
			done = append(done, ro)
		}
	}
	m.renderDriverImport(w, r, pongo2.Context{
		"applied": true,
		"done":    done,
		"failed":  failed,
	})
}
