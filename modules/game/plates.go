package game

import (
	"log/slog"
	"net/http"
	"path"
	"sort"

	"github.com/flosch/pongo2/v6"
	"gorm.io/gorm"
)

// Plates are full-screen graphics meant to be captured as browser
// sources and composited into a video stream with a luma key. The
// operator-facing index below is the only plates page linked from the
// menu; every plate itself is unlinked and unauthenticated so a
// production machine can open it directly.

// fieldPlateIndexRow is one field's line on the plates index. Current
// is the match number of the field's current match, or 0 when the
// field has nothing to show.
type fieldPlateIndexRow struct {
	Field
	Current int
}

// queuePlateIndexRow is one queue offset's line on the plates index.
// Current is the match that offset names, or 0 when the phase has no
// match that far back.
type queuePlateIndexRow struct {
	Offset  int
	Current int
}

// uiViewPlates lists every plate kind the module serves. Each plate
// kind gets a section here and a sibling route subtree; field plates
// are the first.
func (m *Module) uiViewPlates(w http.ResponseWriter, r *http.Request) {
	fields, err := gorm.G[Field](m.db.DB).Find(r.Context())
	if err != nil {
		slog.Error("Error loading fields", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	sort.Slice(fields, func(i, j int) bool {
		return fields[i].ID < fields[j].ID
	})

	rows := make([]fieldPlateIndexRow, 0, len(fields))
	for _, field := range fields {
		row := fieldPlateIndexRow{Field: field}
		plate, err := m.fieldPlateCurrentMatch(r.Context(), field.ID)
		if err != nil {
			slog.Error("Error resolving field plate", "error", err)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}
		if plate != nil {
			row.Current = plate.Match
		}
		rows = append(rows, row)
	}

	queueRows := make([]queuePlateIndexRow, 0, queuePlateIndexCount)
	for offset := 1; offset <= queuePlateIndexCount; offset++ {
		row := queuePlateIndexRow{Offset: offset}
		plate, err := m.queuePlateFor(r.Context(), offset)
		if err != nil {
			slog.Error("Error resolving queue plate", "error", err, "offset", offset)
			m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
			return
		}
		if plate != nil {
			row.Current = plate.Match
		}
		queueRows = append(queueRows, row)
	}

	active, err := m.matchPlateCurrent(r.Context())
	if err != nil {
		slog.Error("Error resolving match plate", "error", err)
		m.ws.DoTemplate(w, r, "errors/internal.p2", pongo2.Context{"error": err})
		return
	}
	matchCurrent := 0
	if active != nil {
		matchCurrent = active.Match
	}

	m.ws.DoTemplate(w, r, "views/game/plates.p2", pongo2.Context{
		"fields":         rows,
		"fieldPlateBase": path.Join(m.basePath, "plates", "field"),
		"matchCurrent":   matchCurrent,
		"matchPlateURL":  path.Join(m.basePath, "plates", "match"),
		"queueOffsets":   queueRows,
		"queuePlateBase": path.Join(m.basePath, "plates", "queue"),
	})
}
