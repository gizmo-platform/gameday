package game

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"gorm.io/gorm"
)

// The tests here pin derived source suppression: a filter whose
// SelectFrom source phase is suppressed for the division being
// scheduled is skipped exactly like a filter whose When condition is
// false. That removes the author's need to mirror a suppressed phase's
// Suppress expression into a When on every filter that reads from it,
// and stops a suppressed source from holding its consumers unschedulable.

// suppressFixture builds two phases: a suppressible source ("Wildcard",
// suppressed below 8 teams) and a consumer ("Semifinals") with one
// filter reading the source. The filter exists as a database row (for
// readiness, which reads rows) and the consumer phase is also returned
// with the same filter attached in memory (for runAdvancementFilters,
// which reads the slice).
func suppressFixture(t *testing.T, m *Module, filterWhen string) (source, consumer GamePhase) {
	t.Helper()

	source = createPhase(t, m.db, GamePhase{
		Name:        "Wildcard",
		Suppress:    "len(Roster) < 8",
		SuppressMsg: "Fewer than 8 teams: no wildcard round",
	})
	consumer = createPhase(t, m.db, GamePhase{Name: "Semifinals"})
	createGateFilter(t, m.db, GamePhaseAdvancementFilter{
		GamePhaseID: consumer.ID,
		Filter:      "SuppressRec",
		Rule:        "WildcardWinner",
		Mode:        GamePhaseAdvancementFilterModeInclude,
		SelectFrom:  source.ID,
		SliceExpr:   "4",
		When:        filterWhen,
	})
	consumer.AdvancementFilters = []GamePhaseAdvancementFilter{
		{
			GamePhaseID: consumer.ID,
			Filter:      "SuppressRec",
			Rule:        "WildcardWinner",
			Mode:        GamePhaseAdvancementFilterModeInclude,
			SelectFrom:  source.ID,
			SliceExpr:   "4",
			When:        filterWhen,
		},
	}
	return source, consumer
}

// gormFirstPhase loads a persisted phase by name.
func gormFirstPhase(t *testing.T, m *Module, name string) (GamePhase, error) {
	t.Helper()
	return gorm.G[GamePhase](m.db.DB).Where(&GamePhase{Name: name}).First(context.Background())
}

// TestDerivedSourceSuppressionSkipsFilter pins that below the source's
// suppression threshold the filter does not run at all: no Apply, no
// candidates, no determinations.
func TestDerivedSourceSuppressionSkipsFilter(t *testing.T) {
	ctx := context.Background()
	m, d := newTestModule(t)
	rec := &recordingFilter{name: "SuppressRec"}
	withFilter(t, rec.name, rec)

	source, consumer := suppressFixture(t, m, "")
	teams := seedTeams(t, d, 7)

	advancing, determinations, err := m.runAdvancementFilters(ctx, consumer, []GamePhase{source}, map[uint]bool{}, "", teams)
	if err != nil {
		t.Fatalf("runAdvancementFilters: %v", err)
	}
	if rec.calls != 0 {
		t.Errorf("filter Apply calls = %d, want 0 (source is suppressed)", rec.calls)
	}
	if len(advancing) != 0 {
		t.Errorf("advancing = %d, want 0", len(advancing))
	}
	if len(determinations) != 0 {
		t.Errorf("determinations = %d, want 0", len(determinations))
	}
}

// TestDerivedSourceSuppressionRunsAboveThreshold pins the other side:
// at or above the threshold the source is not suppressed and the
// filter runs normally.
func TestDerivedSourceSuppressionRunsAboveThreshold(t *testing.T) {
	ctx := context.Background()
	m, d := newTestModule(t)
	rec := &recordingFilter{name: "SuppressRec"}
	withFilter(t, rec.name, rec)

	source, consumer := suppressFixture(t, m, "")
	teams := seedTeams(t, d, 8)

	advancing, _, err := m.runAdvancementFilters(ctx, consumer, []GamePhase{source}, map[uint]bool{}, "", teams)
	if err != nil {
		t.Fatalf("runAdvancementFilters: %v", err)
	}
	if rec.calls != 1 {
		t.Fatalf("filter Apply calls = %d, want 1 (8 teams does not suppress)", rec.calls)
	}
	if len(advancing) != 8 {
		t.Errorf("advancing = %d, want 8", len(advancing))
	}
}

// TestDerivedSourceSuppressionReadiness pins the wedge fix: with the
// source suppressed, the consumer's readiness no longer names the
// source's completion, so the consumer can be scheduled from its other
// inputs. Above the threshold the old block still applies — derived
// suppression may not skip a source that will run.
func TestDerivedSourceSuppressionReadiness(t *testing.T) {
	ctx := context.Background()

	t.Run("suppressed source does not block", func(t *testing.T) {
		m, d := newTestModule(t)
		rec := &recordingFilter{name: "SuppressRec"}
		withFilter(t, rec.name, rec)

		suppressFixture(t, m, "")
		teams := seedTeams(t, d, 7)

		consumer, err := gormFirstPhase(t, m, "Semifinals")
		if err != nil {
			t.Fatal(err)
		}
		phases, complete := loadGateState(t, m, ctx)
		verdict, err := m.phaseSchedulable(ctx, consumer, phases, complete, teams)
		if err != nil {
			t.Fatalf("phaseSchedulable: %v", err)
		}
		if !verdict.CanRun {
			t.Errorf("verdict.CanRun = false, want true; reasons: %v", verdict.Reasons)
		}
	})

	t.Run("running source still blocks", func(t *testing.T) {
		m, d := newTestModule(t)
		rec := &recordingFilter{name: "SuppressRec"}
		withFilter(t, rec.name, rec)

		suppressFixture(t, m, "")
		teams := seedTeams(t, d, 8)

		consumer, err := gormFirstPhase(t, m, "Semifinals")
		if err != nil {
			t.Fatal(err)
		}
		phases, complete := loadGateState(t, m, ctx)
		verdict, err := m.phaseSchedulable(ctx, consumer, phases, complete, teams)
		if err != nil {
			t.Fatalf("phaseSchedulable: %v", err)
		}
		if verdict.CanRun {
			t.Fatal("verdict.CanRun = true, want false while a running source is unfrozen")
		}
		if len(verdict.Reasons) != 1 || !strings.Contains(verdict.Reasons[0], "Wildcard must be complete and frozen first") {
			t.Errorf("reasons = %v, want the source-completion blocker", verdict.Reasons)
		}
	})
}

// TestExplicitWhenWithSuppressedSource pins that an explicit When is
// still honored in both directions: a false When skips as before, and
// a true When does not override the derived skip.
func TestExplicitWhenWithSuppressedSource(t *testing.T) {
	ctx := context.Background()

	t.Run("When true does not resurrect a suppressed source", func(t *testing.T) {
		m, d := newTestModule(t)
		rec := &recordingFilter{name: "SuppressRec"}
		withFilter(t, rec.name, rec)

		source, consumer := suppressFixture(t, m, "true")
		teams := seedTeams(t, d, 7)

		advancing, _, err := m.runAdvancementFilters(ctx, consumer, []GamePhase{source}, map[uint]bool{}, "", teams)
		if err != nil {
			t.Fatalf("runAdvancementFilters: %v", err)
		}
		if rec.calls != 0 {
			t.Errorf("filter Apply calls = %d, want 0 (derived skip beats When true)", rec.calls)
		}
		if len(advancing) != 0 {
			t.Errorf("advancing = %d, want 0", len(advancing))
		}
	})

	t.Run("suppressed source with mirror When stays ready", func(t *testing.T) {
		m, d := newTestModule(t)
		rec := &recordingFilter{name: "SuppressRec"}
		withFilter(t, rec.name, rec)

		suppressFixture(t, m, "len(Roster) >= 8")
		teams := seedTeams(t, d, 7)

		consumer, err := gormFirstPhase(t, m, "Semifinals")
		if err != nil {
			t.Fatal(err)
		}
		phases, complete := loadGateState(t, m, ctx)
		verdict, err := m.phaseSchedulable(ctx, consumer, phases, complete, teams)
		if err != nil {
			t.Fatalf("phaseSchedulable: %v", err)
		}
		if !verdict.CanRun {
			t.Errorf("verdict.CanRun = false, want true; reasons: %v", verdict.Reasons)
		}
	})
}

// TestSourceWithoutSuppressUnchanged pins that the whole feature is
// inert for a source with no Suppress expression: the filter runs and
// readiness keeps the classic source-completion block.
func TestSourceWithoutSuppressUnchanged(t *testing.T) {
	ctx := context.Background()
	m, d := newTestModule(t)
	rec := &recordingFilter{name: "SuppressRec"}
	withFilter(t, rec.name, rec)

	source := createPhase(t, m.db, GamePhase{Name: "Seeding"})
	consumer := createPhase(t, m.db, GamePhase{Name: "Semifinals"})
	createGateFilter(t, m.db, GamePhaseAdvancementFilter{
		GamePhaseID: consumer.ID,
		Filter:      "SuppressRec",
		Rule:        "TopSeeding",
		Mode:        GamePhaseAdvancementFilterModeInclude,
		SelectFrom:  source.ID,
		SliceExpr:   "4",
	})
	consumer.AdvancementFilters = []GamePhaseAdvancementFilter{
		{GamePhaseID: consumer.ID, Filter: "SuppressRec", Rule: "TopSeeding", Mode: GamePhaseAdvancementFilterModeInclude, SelectFrom: source.ID, SliceExpr: "4"},
	}
	teams := seedTeams(t, d, 3)

	advancing, _, err := m.runAdvancementFilters(ctx, consumer, []GamePhase{source}, map[uint]bool{}, "", teams)
	if err != nil {
		t.Fatalf("runAdvancementFilters: %v", err)
	}
	if rec.calls != 1 || len(advancing) != 3 {
		t.Errorf("calls = %d, advancing = %d, want 1 call advancing 3", rec.calls, len(advancing))
	}

	phases, complete := loadGateState(t, m, ctx)
	verdict, err := m.phaseSchedulable(ctx, consumer, phases, complete, teams)
	if err != nil {
		t.Fatalf("phaseSchedulable: %v", err)
	}
	if verdict.CanRun || len(verdict.Reasons) != 1 || !strings.Contains(verdict.Reasons[0], "Seeding must be complete and frozen first") {
		t.Errorf("verdict = %v %v, want the source-completion blocker", verdict.CanRun, verdict.Reasons)
	}
}

// TestSelectTeamsShowsSuppressedSourceNote pins the operator-facing
// note: the select-teams page names the suppressed source and its
// message, so a derived skip is never mistaken for a silent drop.
func TestSelectTeamsShowsSuppressedSourceNote(t *testing.T) {
	m, d := newTestModule(t)
	rec := &recordingFilter{name: "SuppressRec"}
	withFilter(t, rec.name, rec)

	suppressFixture(t, m, "")
	seedTeams(t, d, 7)

	consumer, err := gormFirstPhase(t, m, "Semifinals")
	if err != nil {
		t.Fatal(err)
	}
	code, body, _ := routerReq(t, m, adminContext(), "GET",
		"/ui/mod/game/schedule/phases/"+fmt.Sprint(consumer.ID)+"/select-teams?st=Annealed", "")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	for _, want := range []string{"Wildcard is suppressed", "Fewer than 8 teams: no wildcard round"} {
		if !strings.Contains(body, want) {
			t.Errorf("page is missing %q", want)
		}
	}
}
