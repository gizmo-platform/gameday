# Gameday — AGENTS.md

AI agent reference for the Gameday codebase. Covers architecture, patterns, data models, and workflows.

## Project Overview

Gameday is a robotics competition management system. It provides an on-site web application for tournament operations (team management, match scheduling, scorekeeping) and an offline CLI for schedule generation.

- **Module**: `github.com/gizmo-platform/gameday`
- **Go version**: 1.26.0
- **Primary language**: Go

## Directory Structure

```
.
├── main.go                 # Entrypoint → cmd.Entrypoint()
├── go.mod
├── Dockerfile              # Multi-stage Alpine build, CGO + static SQLite
├── internal/
│   └── cmd/                # Cobra CLI commands
│       ├── root.go         # Root command, slog setup (LOG_LEVEL)
│       ├── onsite.go       # `gameday onsite` parent command
│       ├── onsite_serve.go # `gameday onsite serve` — boots DB, web server, modules
│       ├── onsite_sfx.go   # `gameday onsite sfx [sound]` — play one sound, or announce the clock
│       ├── onsite_tray.go  # `gameday onsite tray` — system tray applet (no webserver)
│       ├── cloud.go        # `gameday cloud` parent command
│       ├── cloud_serve.go  # `gameday cloud serve` — boots DB, web server, modules (cloud scope)
│       ├── bake.go         # `gameday bake` parent command
│       ├── bake_schedule.go# `gameday bake schedule` — offline schedule generation
│       ├── bake_schedules.go # `gameday bake schedules` — batch-anneal embeddable artifacts
│       ├── debug.go        # `gameday debug` parent command
│       ├── debug_game.go   # `gameday debug game`
│       ├── debug_game_genscores.go # Clear + regenerate random scores for a phase
│       ├── debug_game_lint.go # Lint a game setup file (parse, expr, references, advancement simulation)
│       ├── debug_best.go   # `gameday debug best` parent command
│       ├── debug_best_genscores.go # Wipe + randomize BEST external scores
│       ├── version.go      # `gameday version`
│       └── util.go         # CLI utilities
├── modules/                # Pluggable web modules
│   ├── type.go             # modules.Web interface definition
│   ├── registry.go         # Module registry, ResolveModules, tie-breaker registry
│   ├── contestdata.go      # ContestDataRow + ContestDataClearer optional capability interface
│   ├── drivers.go          # Driver + DriverRoster capability, process-wide provider registry
│   ├── team/
│   │   ├── init.go         # Module registration ("team", required)
│   │   ├── team.go         # Team + Division models, Team CRUD, CSV import, cloud routes, embed ui/*
│   │   ├── cloud.go        # Cloud import handlers, cloud JSON endpoints, upsertTeamRows
│   │   ├── roles.go        # ParticipationRole registry (Exhibition, NonAdvancing), parse + import normalize
│   │   ├── packing.go      # PackGroup + PackGroupMember models, DivisionPacking accessor, Packing UI
│   │   └── ui/p2/views/team/         # list, form_single, form_bulk, import_cloud, divisions/*, packing/*
│   ├── game/
│   │   ├── init.go         # Module registration ("game", depends on team)
│   │   ├── module.go       # Game state, MatchState enum, MatchPlacement, TeamModule
│   │   ├── schedule.go     # Schedule UI + division-aware generation
│   │   ├── packing.go      # Packing groups: division configs, wave numbering, warnings, block summary
│   │   ├── clock.go        # Match clock: models, handlers, timers
│   │   ├── clock_match.go  # Clock-driven match state transitions
│   │   ├── scoreboard.go   # Scoreboard views
│   │   ├── scorecard.go    # Scorecard views
│   │   ├── team_schedule.go # Per-team printable schedule sheets (one block per team)
│   │   ├── schedule_show.go # Grid schedule ?show= cell composition (number, name, DN)
│   │   ├── setup.go        # Game setup (applyGameConfig shared with cloud import)
│   │   ├── cloud.go        # Cloud import handlers + public /cloud/setup YAML export
│   │   ├── export.go       # ExportContestData: portable contest schedule/scorecard export
│   │   ├── cleardata.go    # modules.ContestDataClearer: counts + delete of this module's contest-keyed rows
│   │   ├── push.go         # Cloud push: store endpoint, PushContestData, push UI
│   │   ├── cloud_scorecards.go # Cloud scorecards-by-team lookup page (cloud scope)
│   │   ├── plates.go       # Plates index page (video composite graphics, menu-linked)
│   │   ├── field_plates.go # Field lower-third plates: current-match resolution, page + JSON poll
│   │   ├── match_plates.go # Centered current-match-number plate: page + JSON poll
│   │   ├── queue_plates.go # Queue plates: teams due one match back from the clock, page + JSON poll
│   │   ├── advancement.go  # Team advancement logic
│   │   ├── drivers.go      # Driver rotation: offsets across phases, who is up per placement
│   │   ├── lint.go         # LintConfig: setup-file validation (expr, references)
│   │   ├── lint_simulate.go # LintSimulation: synthetic-roster advancement walkthrough + notes
│   │   ├── filters.go      # Scoreboard filtering
│   │   ├── filter_scoreboard.go
│   │   ├── filter_participation_role.go # ParticipationRole advancement filter
│   │   ├── debug.go        # Module-level debug endpoints
│   │   ├── util.go
│   │   └── ui/p2/          # Embedded templates (views/game/* incl. import_cloud, partials/scorecard*)
│   ├── best/
│   │   ├── init.go         # Module registration ("best", optional, depends on game)
│   │   ├── module.go       # BEST:ADMIN permission, scores + awards routes, GameModule interface
│   │   ├── scores.go       # Scores view
│   │   ├── awards.go       # Award registry, Scorer, dense ranking engine, awards page
│   │   ├── performance.go  # Robot Performance points derived from the Seeding phase
│   │   ├── best_award.go   # BEST Award composite scorer + eligibility diagnosis
│   │   ├── drivers.go      # TeamDriver roster model, DriverRoster provider, roster pages (BEST:DRIVERS)
│   │   ├── rotation.go     # DriverAnchor rotation anchors, anchored roster edits, deactivate/reactivate
│   │   ├── xlsx_import.go  # Temporary 2026 XLSX driver roster importer (delete next season)
│   │   ├── type.go         # ScoreType + TeamScoreValue models
│   │   ├── debug.go        # DebugGenerateScores
│   │   └── ui/p2/views/best/   # scores.p2, awards.p2, drivers.p2, drivers_team.p2, drivers_import.p2
│   └── contest/
│       ├── init.go         # Module registration ("contest", cloud+onsite, required)
│       ├── module.go       # Contest (+ frozen flag) and ContestRoster models, contest CRUD, freeze/unfreeze, Clear Data, roster routes, cloud JSON endpoints
│       ├── cloud.go        # Public cloud JSON endpoints (contest list, per-contest roster)
│       ├── onsite.go       # OnsiteModule: "My Contest" screen, selection, auto-import of roster + game
│       ├── roster_filter.go # Public roster page filters (search, division, region, role)
│       └── ui/p2/views/contest/    # list, form, roster, roster_add, my_contest
├── pkg/
│   ├── cloud/              # Client for the cloud instance (base URL, auth seam, per-feature files)
│   │   ├── client.go       # Client, New, Do/DoBytes/DoJSON, options (WithBaseURL/WithTimeout/WithAuthenticator/WithBasicAuth/WithRequestCompression)
│   │   ├── auth.go         # Authenticator interface + ready BasicAuth
│   │   ├── teams.go        # RegionInfo/TeamInfo wire shapes, GetRegions/GetRegionTeams
│   │   ├── games.go        # GetGameFile (raw YAML bytes from the public game setup endpoint)
│   │   ├── contests.go     # ContestInfo wire shape, GetContests/GetContestRoster
│   │   ├── scores.go       # ContestPlacement wire shape, PushContestData
│   │   └── client_test.go
│   ├── db/
│   │   └── db.go           # GORM wrapper (options, SQLite default, Postgres via DSN), Raw(), InsertOrUpdate[T]
│   ├── web/
│   │   ├── server.go       # Server struct, Chi router, Pongo2, Authware, admin routes
│   │   ├── authz.go        # Permission struct, InstallPermission, RequirePermission, GuardRoute
│   │   ├── middleware.go   # ProfileKey context injection, Profile.HasPermission logic
│   │   ├── body.go         # RequestBody: gzip-aware request body reading for upload endpoints
│   │   ├── tmpl.go         # DoTemplate helper, AddTemplateLoader
│   │   ├── tmpl_debug.go   # DebugTemplateLoader (on-disk templates, embedded fallback)
│   │   ├── nav.go          # NavElement (Weight-sorted), NavChild, AddNavElement
│   │   ├── users.go        # User CRUD, authwareBackend (bcrypt gameday backend)
│   │   ├── tokens.go       # APIToken model, token generation, AuthToken (Bearer), token admin handlers
│   │   ├── admin.go        # Admin UI handlers (profile list, permission assignment)
│   │   ├── login.go        # Login/landing views
│   │   ├── option.go       # WithDB, WithTemplateDebug, EventBus options
│   │   ├── util.go         # StrToUint, PageParams, Paginate scope
│   │   ├── error_templates_test.go
│   │   ├── tmpl_debug_test.go
│   │   ├── eventbus_test.go
│   │   └── ui/             # Embedded core web assets
│   │       ├── p2/         # Core templates: base.p2, fullscreen.p2, login.p2,
│   │       │               # fragments/nav.p2, view/admin/*, errors/*
│   │       └── static/     # css/theme.css (print + theme toggle switch), css/scorecard.css, js/mustache.js, js/eventbus.js, js/theme.js, js/navbar.js
│   ├── event/              # Publish/subscribe event bus + websocket export
│   │   ├── event.go        # Event, Envelope, system type constants
│   │   ├── bus.go          # Bus, New, Options, Publish/Subscribe/Close, replay ring
│   │   ├── handler.go      # ServeWS + Handler (coder/websocket, JSON wire format)
│   │   ├── bus_test.go
│   │   └── handler_test.go
│   ├── announcer/          # Match clock events → sound playback
│   │   ├── announcer.go    # Announcer, New, Options (WithPlayer/WithBus/WithServer), Run, SoundFor, EventTypes
│   │   └── announcer_test.go
│   ├── sfx/                # One-shot sound effect playback (gopxl/beep)
│   │   ├── sfx.go          # Player, New, Options (WithFS/WithDir), Play/PlayAndWait/Duration/Stop/Close/Sounds
│   │   ├── speaker.go      # Process-wide audio sink (speaker.Init), open timeout
│   │   ├── embed.go        # Embedded sound library (all:sounds, fs.Sub to base names)
│   │   ├── sounds/         # Checked-in .wav files (embedded via embed.FS)
│   │   └── sfx_test.go
│   ├── schedgen/           # Offline schedule generation
│   │   ├── anneal.go       # Annealed generator: fixed-shape late-acceptance search
│   │   ├── baked.go        # BakedSchedule artifacts: embed.FS archive, lookup, materialize
│   │   ├── baked/          # Checked-in YAML artifacts (embedded via embed.FS)
│   │   ├── common.go       # Config, DivisionConfig, Schedule, Round, Match, Location
│   │   │                  # Generator interface, GeneratorFactory, GenerateSchedule
│   │   ├── degradation.go  # Active match width: tiers, ceiling guard, ResolveWidth
│   │   ├── division.go     # GenerateDivisionSchedule (per-division + interleave)
│   │   ├── bid.go          # Balanced Incomplete Block Design generator
│   │   ├── random.go       # Random seeding generator
│   │   ├── oneshot.go      # One-shot generator
│   │   ├── score.go        # Schedule scoring (ClosestReplay, diversity metrics)
│   │   ├── bid_test.go     # BIBD smoke + larger team tests
│   │   ├── degradation_test.go # Width tier/ceiling/rotation + generator integration tests
│   │   └── division_test.go
│   └── buildinfo/
│       └── buildinfo.go    # Version, Commit, BuildDate (ldflags injection)
└── test_data/              # Schedule fixtures (YAML) + team import CSVs
```

## Architecture

### High-Level Flow

```
CLI (cobra) → Modules (chi routers) → Web Server (pkg/web) → Database (gorm + sqlite)
                ↕
        Schedule Generation (pkg/schedgen, offline "bake" command)
```

### CLI Layer (`internal/cmd/`)

- Uses **Cobra** for command structure.
- `main.go` calls `cmd.Entrypoint()`.
- `root.go` configures `slog` based on `LOG_LEVEL` env var, then executes the root command.
- Five top-level commands:
  - **`onsite`** — Web server operations (`serve` subcommand boots the full app in the `onsite` scope; supports `--debug` template debug mode; `sfx` subcommand plays one named sound effect and exits, or with no argument announces a running server's match clock until interrupted; `tray` subcommand runs a standalone system tray applet — build info, clock-sound announcement, one test entry per sound, and Exit, no webserver, DB, or modules)
  - **`cloud`** — Web server operations for the cloud entrypoint (`serve` subcommand is almost identical to `onsite serve` but resolves modules in the `cloud` scope, e.g. excludes the onsite-only `best` module; supports `--debug` template debug mode)
  - **`bake`** — Offline schedule generation (`bake schedule <gen> <rounds> <fields> <positions> <teams>`; `bake schedules --teams 8-64 ...` batch-bakes embeddable annealed artifacts)
  - **`debug`** — Database manipulation tools (`debug game genscores <phase>`, `debug game lint <file> [--quick]`, `debug best genscores`)
  - **`version`** — Print build info

### Web Server (`pkg/web/`)

- **Router**: Chi v5 (`github.com/go-chi/chi/v5`)
- **Templates**: Pongo2 v6 (`github.com/flosch/pongo2/v6`) loaded from embedded `pkg/web/ui/p2` directory; module template loaders are added at runtime via `AddTemplateLoader`
- **Static files**: Embedded `pkg/web/ui/static` served at `/static/*` via `http.FileServer`
- **Auth**: `github.com/the-maldridge/authware` with custom `gameday` bcrypt backend (htpasswd backend is also blank-imported in `onsite_serve.go`; `AUTHWARE_BASIC_MECHS` defaults to `"gameday"` if unset). The same `gameday` backend also implements `authware.TokenAuthenticator` for Bearer API tokens (`tokens.go`): `AUTHWARE_TOKEN_MECHS` defaults to `"gameday"` if unset, so `Authorization: Bearer <token>` requests are validated against the `api_tokens` table and resolve to the owning user's profile and permissions. Tokens are managed per-user under `/admin/user/{id}/tokens`.
- **Database**: `*gorm.DB` (via `*db.DB`) passed via `WithDB()` option

**Server bootstrap** (`server.go`):
1. Create Chi router
2. Set up Pongo2 with embedded templates (or `DebugTemplateLoader` when `--debug` is set)
3. Register template filters (`hasPermission`, `hasPermissionExact`)
4. Auto-migrate core tables (`Permission`, `Profile`, `User`, `APIToken`)
5. Install `CORE:ADMIN` permission (idempotent)
6. Create default admin user if none exist (uses `GAMEDAY_ADMIN_INIT_PW` or `"GameOn!"`)
7. Add Admin nav element (weight 99)
8. Initialize Authware with `gameday` backend, wire session + profile middleware
9. Mount static files and core routes (`/admin/*`, `/login`, `/logout`, `/ui`)

### Module System (`modules/`)

**Interface** (`modules/type.go`):
```go
type Web interface {
    Router() chi.Router
    Migrate() error
    NavList(string) []web.NavElement
    TemplateLoader() pongo2.TemplateLoader
}
```

**Registration** (`modules/registry.go`): Each module package registers itself from `init()`:
```go
modules.Register(modules.ModuleInfo{
    Name:         "game",
    Scopes:       []string{"onsite", "cloud"},
    Dependencies: []string{"team"},
    Required:     true,
    Factory: func(scope string, db *db.DB, server *web.Server, deps modules.ModuleDeps) modules.Web {
        return New(scope, db, server, deps)
    },
})
```

- `ModuleInfo` declares `Name`, `Scopes` (entrypoints the module supports), `Dependencies` (module names that must be created first), `Required` (always loaded when scope matches, regardless of env), and `Factory`.
- `Register` panics on duplicate names or if a required module depends on a non-required one.
- `ResolveModules(scope, db, server)` filters by scope, applies the `GAMEDAY_MODULES` env var (comma-separated whitelist of optional modules), validates the dependency graph, topologically sorts (deterministic via alphabetical queue tie-breaks), and instantiates modules in order (passing the scope to each factory), returning a name-keyed `ModuleDeps` map.
- **Scope-conditional routes**: the scope is threaded factory → `New(scope, ...)` and each module registers routes conditionally on it when building its single router. A process runs exactly one scope, so the route sets are mutually exclusive per instance: the cloud-scoped `team` module registers only the cloud JSON endpoints (not the import handlers) and the cloud-scoped `game` module registers the shared configuration/setup screens plus `GET /cloud/setup` (not the scoreboard, timekeeping, match clock, or import routes). Nav lists follow suit (e.g. the cloud-scoped game module emits only the "Configuration" and "Setup" children; the team module omits the "Cloud Import" child on cloud).

**Current module registry**:

| Name | Scopes | Required | Dependencies | Permissions |
|------|--------|----------|--------------|-------------|
| `team` | onsite, cloud | yes | — | `TEAM:ADMIN` |
| `game` | onsite, cloud | yes | team | `GAME:ADMIN`, `GAME:SCHEDULE`, `GAME:REFEREE`, `GAME:TIMEKEEPER`, `GAME:SYNCHRONIZE` |
| `best` | onsite, cloud (inert) | no | game | `BEST:ADMIN`, `BEST:DRIVERS` |
| `contest` | onsite, cloud | yes | team, game | `CONTEST:ADMIN` |

**Mounting** (`onsite_serve.go`): For each resolved module:
1. `w.Mount("/ui/mod/<name>", handle.Router())`
2. `w.AddNavElement(handle.NavList(prefix)...)`
3. `w.AddTemplateLoader(handle.TemplateLoader())`
4. `handle.Migrate()`

**Startup seeding** (`Migrate`): beyond `AutoMigrate`, each module guarantees its built-in rows on every boot (idempotent get-or-create): the `team` module seeds its static divisions plus the `Open` division, and the `game` module seeds a `Field` named `Field 1`.

**Dependency injection**: Modules access other modules through the `deps modules.ModuleDeps` map in their constructor, e.g. `deps["team"].(game.TeamModule)` in `game/module.go:332`. There is no functional-options layer for modules; constructors take positional `(scope, db, server, deps)` arguments.

**Optional capabilities**: Beyond the required `Web` interface, a module may implement an optional capability interface, and consumers discover it by type-asserting each entry of `deps`. A module that does not implement one is simply skipped, never an error. `modules.ContestDataClearer` (`modules/contestdata.go`) is the example: it lets the contest screen erase everything tied to one contest without reaching into other modules' tables (see Clearing Contest Data below). Consumer-side interfaces normally live in the consumer package (cf. `contest.TeamModule`, `best.GameModule`), but this one lives in `modules` because its signature returns a type (`ContestDataRow`) the game module must reference, and `game` cannot import `contest` (dependency cycle): the same seam as `game`'s `TableName()` shadow structs, inverted.

**Driver rosters**: `modules/drivers.go` holds a second process-wide provider registry (`RegisterDriverRoster`/`GetDriverRoster`) for the `DriverRoster` capability (`TeamDrivers(ctx) (map[uint][]Driver, error)`, teamID → drivers in roster order, and `RotationAnchors(ctx) (map[uint][]RotationAnchor, error)`). The same file holds the rotation math both sides share, `RotationIndex` and `DriverAt`, so the editor's "who is due" and the printouts' "who drives" can never disagree. It is a registry rather than a `deps` type-assertion because the consumer (`game`) is constructed before the provider (`best`, which depends on game), so game's deps can never contain it. BEST registers from `New()` (only when it has a database; lint builds it with nil arguments), the most recent registration wins (tests build one module per database), and `nil` clears it. `Driver{Number, Name, Named}` carries the display name with the `DriverDisplayName` fallback (`Driver #N`) already applied; `Named` says whether one was supplied. See Driver Rotation under BEST.

**Tie-breakers**: `registry.go` also holds a global tie-breaker registry (`RegisterTieBreaker`/`GetTieBreaker`) for ranking tied teams. A module's tie-breaker is registered when its `New()` runs rather than from `init()`, so the name only resolves while the module is loaded (an unloaded module makes `LintConfig` report an unknown `TieBreaker` instead of silently resolving to a no-op); `best.registerTieBreaker()` is idempotent for processes that construct the module more than once.

**Phase roles**: `roles.go` holds a global phase-role registry (`RegisterPhaseRole`/`ValidPhaseRole`/`PhaseRoles`). A `PhaseRole` is a string kind naming the competitive purpose of a phase (`GamePhase.Role`, YAML `Role`, column `phase_role`); it is the stable cross-module handle for querying phases without knowing author-assigned IDs. The game module statically registers `Exhibition`, `Seeding`, `Semifinal`, `Final` from its package init; other modules register their own roles from `init()` (BEST registers `Wildcard`). `RegisterPhaseRole` panics on an empty or duplicate role. The empty role means "no role assigned": it is always valid in lint but never registerable. `LintConfig` rejects an unregistered `Role`.

**Participation roles**: `modules/team/roles.go` holds a parallel global registry for a *team's* competitive standing (`RegisterParticipationRole`/`ValidParticipationRole`/`ParticipationRoles`, plus `ParseParticipationRole` for operator/filter input). A `ParticipationRole` is deliberately orthogonal to `PhaseRole`: a PhaseRole names what a phase is for, a ParticipationRole names how a team competes. The team module registers `Exhibition` and `NonAdvancing`; other modules may register their own from `init()` — BEST registers `RookieBowl` and `InnovationLeague` (split-championship standings), and `cloud serve` blank-imports `modules/best` (the module itself never loads in the cloud scope) so both entrypoints share one roster vocabulary.

**Static divisions**: `modules/team/team.go` holds a third process-wide registry, `RegisterStaticDivision`, for divisions that must exist under a fixed ID below `DynamicDivisionStartID` (100). BEST registers `Collegiate` (2), `UIL-L` (10), `UIL-M` (11) and `UIL-S` (12) from its package `init()`, so they are seeded in every scope that links the package (the cloud included) whether or not the module loads. `Migrate` seeds them on every boot: an ID held by a different name is an error, and a division of the same name that predates the registration (a dynamic row, ID >= 100) is **adopted**: `adoptDivision` moves it to the fixed ID in one transaction, re-pointing `teams`, `pack_group_members` and `field_divisions`. Static divisions cannot be deleted or renamed, and editing one keeps `Static` (the upsert writes every column). The divisions `setval` never moves the Postgres sequence backwards (it takes the larger of 100 and `MAX(id)`), and creating a division inserts rather than upserts, so an ID collision fails instead of overwriting a row. Test fixtures that create divisions by hand must stay clear of IDs 2 and 10-12 whenever the BEST package is linked into the test binary (`modules/game` tests are). The empty role is the default state and is valid everywhere but never registerable; `StandardRoleToken` ("Standard") is its display spelling in dropdowns and filter rules — `ParseParticipationRole` resolves both `""` and `"Standard"` to the empty role, and the token never stores or travels the wire. Roles are **inert tags**: no screen, plate, scoreboard, award, or query changes behavior because of them; the only consumer is the game module's `ParticipationRole` advancement filter (see Advancement Filters). The admin team list can filter by role, which only narrows what is shown. Authoring home: the cloud contest roster (`ContestRoster.Role` per contest); it syncs to onsite on the roster wire and lands on `Team.Role` (column `participation_role`, spelled out because `role` is quoted inconsistently in raw SQL — same precedent as `phase_role`). Onsite operators can edit the role per team and per roster row; cloud re-imports never overwrite the onsite value (see Roster and Cloud Team Import).

**Division order**: wherever divisions are listed or iterated they come in **ID order**, so the built-in ones (low IDs) lead and dynamic ones follow in creation order: the team module's lists, filters and forms, the contest roster filter, the scoreboard's `?by=division` cycle, the field form, and `whenDivisions` (per-division passes). Names are for display only and never sort anything.

### Navigation

`NavElement` carries a `Weight`; `AddNavElement` keeps the list sorted by descending weight. Current weights: Admin = 99, Team = 80, Game = 79. When adding a new module nav element, pick a weight that preserves the desired left-to-right order.

## Frontend (Bulma CSS)

The entire UI was ported to **Bulma CSS 1.0.4** (commit `616d610`):

- `pkg/web/ui/p2/base.p2` loads Bulma 1.0.4 from `/static/css/bulma.min.css` (not checked in; the Dockerfile downloads it from jsDelivr into `pkg/web/ui/static/css/` before building), followed by `/static/css/theme.css`, then `/static/js/theme.js` (dark-mode toggle, applied before first paint) and `/static/js/navbar.js` (`defer`, mobile burger toggle), then includes `fragments/nav.p2`.
- `theme.css` holds print rules plus the theme-toggle switch styles (Bulma 1.0.4 ships no `.switch` component, so the switch is hand-rolled in `theme.css` using Bulma CSS variables). Custom layout is done with Bulma utility classes in templates.
- **Dark mode**: the nav bar carries a toggle switch next to the login/logout button (`fragments/nav.p2`, `#theme-toggle`). `js/theme.js` flips Bulma's dark mode by setting `data-theme="light"` or `data-theme="dark"` on `<html>` (per the Bulma dark-mode docs; the attribute is always set, never removed, so the choice overrides the system's `prefers-color-scheme` in both directions) and persists the choice in `localStorage` (`gameday-theme`). The script is portable (no framework, no build step) and is loaded in `<head>` of `base.p2` and `login.p2` so the persisted theme applies before first paint. The switch shows an inline sun SVG (light) or moon SVG (dark).
- **Schedule printing** (`@media print` in `theme.css`; schedule templates `views/game/schedule.p2`, used onsite and by the cloud Schedules pages, and `schedule_preview.p2`):
  - **Light mode:** schedules always print light. The print block re-applies Bulma's light-theme value for each of the 35 variables the dark theme changes, plus `color-scheme: light`. It does this under `:root:has(.gameday-schedule)`, which outranks both `[data-theme=dark]` and the `prefers-color-scheme: dark` `:root` rule, and sits on `<html>` so Bulma's derived colours recompute. The values come from `bulma.min.css` 1.0.4's `[data-theme=light]` block; re-derive them if Bulma is upgraded.
  - **Black text:** position-coloured cells set `color: black;` so text stays readable on the pastel backgrounds in dark mode on screen.
  - **Packed layout to save paper:** the `.section` padding, the box's padding, shadow and radius, and the flex centering are removed. The grid (`table.schedule-table`) is full-width with `table-layout: fixed`. R/M columns are pinned to `2.4em` by the templates' `<colgroup><col class="schedule-rm">`; fixed layout otherwise takes widths from the colspan header row. Cells are compact (9pt, `0.15em 0.3em` padding, `overflow-wrap: anywhere` so a long name wraps rather than overflowing). `thead` repeats on every page, rows never split across pages, and `@page` margins are `0.4in`. The preview's Accept button is `noprint`.
  - **Landscape:** schedules with 2+ fields get `schedule-wide` on their outer box (`{% if fields|length > 1 %}`), which maps to the landscape named page `@page wide` (Chrome/Edge 85+, Firefox 110+, Safari 18+; older browsers print portrait). Single-field schedules stay portrait, which fits more match rows per page.
  - **One sheet per team:** the team schedule page (`views/game/schedule_teams.p2`) prints one team per page: every `.schedule-team-block` asks for `break-before: page` (with the `page-break-before: always` alias) except the first, which the template marks `schedule-sheet-first` so the heading keeps page 1. Forcing the break *before* rather than *after* a sheet cannot leave a blank page at the end of the job. `@media print` also puts `body.has-docked-footer` back into block flow (its footer is `noprint` anyway, and forced breaks inside a flex item are the least reliable thing in paged layout), and every block carries a `schedule-sheet-context` phase line that is `display: none` on screen and shown in print, since a printed sheet has no page header to share. See Team Schedule Sheets below.
  - **Sheet columns:** a sheet table adds `schedule-team-table` and replaces the grid's fixed layout with `table-layout: auto`. The Field and Position columns (`schedule-team-meta`) are asked for `1%` and their cells set `nowrap`, while Playing With (`schedule-team-players`) is asked for `100%` — under auto layout the meta columns then hug their content and Playing With absorbs everything left. These tables also set `overflow-wrap: normal` on their cells: the grid's `anywhere` wrap lets a squeezed column split a match number like "13" across two lines.
  - **Measured on letter paper:** 21 matches 2 → 1 page; 40 matches 3 → 2; a 10-match 2-field schedule 2 portrait → 1 landscape; a 12-team phase on the team schedule page → 12 pages, one per team.
  - **Verifying print output:** nothing tests CSS, so printed layout is checked by rendering the page and printing it: write the rendered HTML with `/static/…` rewritten to `file://…` paths, run `google-chrome-stable --headless --no-pdf-header-footer --print-to-pdf=out.pdf page.html`, then `pdfinfo out.pdf` for the page count and `pdftotext -layout -f N -l N out.pdf` to read page N back as text. For box measurements, append a script that writes `getBoundingClientRect()` results into the DOM and dump it with `--dump-dom --virtual-time-budget=3000`.
  - The old `#content` print rule was dead (the layout element is `#container`, which nothing styles) and was removed.
- `scorecard.css` remains for scorecard-specific styling (large score total, fieldset layout).
- The nav fragment (`fragments/nav.p2`) uses Bulma's collapsible `navbar` structure.
  - **Structure:** a `nav.navbar.noprint` holds the `navbar-brand` (logomark, then a `<button class="navbar-burger">` as its last child; a real button so it is keyboard-reachable, and Bulma resets its native styling). Next comes a `div.navbar-menu#gameday-navbar-menu` wrapping `navbar-start` and `navbar-end`.
  - **Mobile:** below 1024px Bulma hides the menu until it has `is-active`. `static/js/navbar.js` (loaded with `defer` in `base.p2`) toggles `is-active` on the burger, which turns into a cross, and on the menu named by its `data-target`. It mirrors the state into `aria-expanded`. In the open menu each module's dropdown items are listed under their heading (Bulma's touch behaviour).
- Page layout uses `section` > `#container` > `{% block content %}`.
- **Footer** (`base.p2`): every page built on `base.p2` ends with a Bulma `footer.footer.gameday-footer.noprint` reading "Gameday by Gizmo Mechatronics · <version>" (`buildVersion`, injected by `DoTemplate` from `buildinfo.Version`).
  - **Docked:** `<body class="has-docked-footer">` is a flex column with `min-height: 100vh`, and its `.section` has `flex: 1 0 auto`. The footer therefore sits at the bottom of the viewport on short pages and below the content on tall ones (scrolled into view); it never overlays content.
  - **Low contrast on purpose:** `--bulma-footer-padding` is shrunk to `0.75rem 1.5rem` (Bulma's default is `3rem 1.5rem 6rem`), with `0.75rem` text in `--bulma-text-weak` at `opacity: 0.7`.
  - **Not printed** (`noprint`).
  - `fullscreen.p2` and `login.p2` have their own layouts and no footer.
- `fullscreen.p2` is an alternate layout used by the scoreboard (no nav).
- **Landing page** (`/ui`, `uiViewLanding` in `login.go`, `landing.p2`): varies by the server's scope, set with `web.WithScope` by `onsite serve` / `cloud serve`.
  - **Onsite:** a welcome box with a login notice. Logged out, it says login is required and shows a Login button; logged in, it shows "Logged in as <user>". It also lists the URLs other computers on the event network can use (`advertisedURLs`, `lan.go`).
    - If `GAMEDAY_ADVERTISE_ADDR` is set, only that address is shown, with the listen port appended when it has none. This is the only correct answer behind Docker/NAT or a proxy.
    - Otherwise every IPv4 address of interfaces that are up is listed, computed per request. Loopback, link-local (`169.254/16`) and IPv6 addresses are skipped, as are interfaces named `docker*`, `br-*`, `veth*` and `virbr*`. Enumeration goes through the `listInterfaceAddrs` variable so tests can stub it.
    - The port comes from the address passed to `Serve`, falling back to `GAMEDAY_PORT`/`8080`.
    - With no usable address the box tells the operator to set `GAMEDAY_ADVERTISE_ADDR`.
  - **Cloud:** a box showing `GAMEDAY_CLOUD_WELCOME_MSG`, read per request. It is plain text, rendered as `escape | linebreaksbr | safe`: the operator's text is escaped exactly once and newlines become `<br />`. Logged-out users also get a hint linking to Game → Scorecards. Without a message the box shows a "Welcome to Gameday" heading.
  - **No scope set** (e.g. tests): empty content.
  - pongo2 `{# #}` comments are single-line only; use `{% comment %}` for multi-line comments.
- Standard error templates live at `pkg/web/ui/p2/errors/` (`internal.p2`, `unauthorized.p2`) and are rendered directly by handlers on failures.

**Template debug mode**: `gameday onsite serve --debug` enables `web.WithTemplateDebug`. In debug mode:
- Core templates load from the on-disk source tree (`pkg/web/ui/p2`) with a fallback to embedded templates, via `web.DebugTemplateLoader(dir, embedded)` (`pkg/web/tmpl_debug.go`), and the `TemplateSet` is in `Debug` mode so templates are re-ingested on every render.
- Each module's `TemplateLoader()` checks `ws.TemplateDebug()` and returns a `DebugTemplateLoader` rooted at its own `ui/p2` directory.

## Authentication & Authorization

### Library
- `github.com/the-maldridge/authware` — auth framework
- `golang.org/x/crypto/bcrypt` — password hashing

### Data Models

**`User`** (`pkg/web/users.go`):
- `ID uint`
- `Login string` (unique)
- `Secret []byte` (bcrypt hash)
- `ProfileID uint` → links to `Profile`

**`Profile`** (`pkg/web/middleware.go`):
- `ID uint`
- `Username string`
- `Permissions []Permission` (many-to-many via `profile_permissions` join table)

**`Permission`** (`pkg/web/authz.go`):
- `ID uint`
- `Module string` (e.g., `CORE`, `GAME`, `TEAM`, `BEST`)
- `Grant string` (e.g., `ADMIN`, `SCHEDULE`, `REFEREE`, `TIMEKEEPER`)

**`APIToken`** (`pkg/web/tokens.go`):
- `ID uint`
- `Label string` (operator-chosen display name)
- `Prefix string` (first 8 chars of the plaintext, for display)
- `Hash string` (unique; SHA-256 hex digest of the plaintext — the plaintext is never stored)
- `CreatedAt time.Time`
- `UserID uint` → links to `User`

A token authenticates as its owner: `AuthToken` resolves the digest to the owning `User`, and the existing profile middleware then applies that user's permissions to the request.

### Permission Hierarchy (`middleware.go:HasPermission`)

Three-tier check:
1. **Exact match** — `Module:Grant` exactly matches test
2. **Module admin** — `Module:ADMIN` covers any grant in that module
3. **Core admin** — `CORE:ADMIN` is universal access

### Template Filters

- `hasPermission(module, grant)` — hierarchical check (respects admin escalation)
- `hasPermissionExact(module, grant)` — exact match only

### Middleware

- `ProfileKey` context key: injects `*Profile` into request context
- `RequirePermission(permission)` — HTTP middleware for route protection
- `GuardRoute(permission, handler)` — wraps a single handler with permission checking (most common pattern in module routes)
- `GuardLogin(handler)` — wraps a single handler so only a logged-in user (an `authware.User` in the context) reaches it, regardless of permissions; anonymous requests get the same `401` HTML/JSON denial as the permission guards (the HTML page omits the "required permission" sentence when no permission is involved)
- **Denial status codes**: both guards deny with an explicit status — `401` when the request has no `authware.User` (not logged in) and `403` when a user is present but lacks the permission. This matters for API consumers (e.g. the `pkg/cloud` client treats any 2xx as success, so a 200 denial would silently "succeed").
- **Denial body content negotiation**: when the request's `Accept` header includes `application/json` (the `pkg/cloud` client always sends it), the denial body is a JSON object `{"error": "<message>"}` with `Content-Type: application/json` (message: "Please log in to access this resource." for 401, "You do not have permission to access this resource." for 403). Otherwise the guards render the HTML `errors/unauthorized.p2` page. The cloud client's `NewErrorFromBody` parses a JSON `{"error": ...}` body into `Error.Message` (falling back to the trimmed raw body), so the push page's danger notification shows the clean message rather than a block of HTML.

### Admin UI

- User management: `/admin/user/` (list, create, password reset, delete)
- API tokens: `/admin/user/{id}/tokens` (list, create, delete). A token is a random `gd_`-prefixed value; only its SHA-256 hex digest is stored, the plaintext is shown exactly once on the create response (rendered directly, not a redirect), and a short prefix is kept for display. Deleting a user cascades to its tokens (deleted before the user for FK ordering on Postgres).
- Profile permissions: `/admin/profile/` → `/admin/profile/{id}/permissions`
- The profile permissions page renders one `<fieldset>` per module, its legend being the module name through pongo2's `title` filter (`GAME` → `Game`). Each fieldset holds a checkbox per grant, also `title`-cased (`TIMEKEEPER` → `Timekeeper`), checked when the profile holds that exact grant. `groupPermissions` (`admin.go`) groups and sorts modules and grants alphabetically in Go rather than SQL, because `grant` is a reserved word in Postgres.
- Permission assignment uses GORM `Association("Permissions").Replace()` with the checked boxes (unchecking all clears the profile's permissions)

## Key Patterns

### Module Constructors

Module constructors are positional, not option-based; the first argument is the entrypoint scope (`"onsite"` or `"cloud"`), which the module uses to register scope-conditional routes:
```go
func New(scope string, db *db.DB, ws *web.Server, deps modules.ModuleDeps) *Module
```

`web.Server` still uses functional options: `WithDB(d *db.DB)`, `WithTemplateDebug(bool)`, `WithScope(string)` (the entrypoint scope, exposed as `Server.Scope()`, used by the landing page).

### Generic DB Helpers

`db.New(opts ...Option)` opens the connection. Options: `db.WithDriver(name)` selects the database type (`db.DriverSQLite` is the default; `db.DriverPostgres` is also supported), `db.WithPath(path)` and `db.WithEnvPath(name)` override the SQLite file path, and `db.WithDSN(dsn)` / `db.WithEnvDSN(name)` override the PostgreSQL DSN. Without options the default is SQLite at `GAMEDAY_DB` (default `gameday.db`). The driver is selected centrally by `GAMEDAY_DB_DRIVER` (default `sqlite`); when set to `postgres` the DSN is read from `GAMEDAY_DB_DSN`, so switching backends is a pure env-var change with no entrypoint or code changes (path-based options are ignored under Postgres). Entrypoints pick their own default path: `onsite serve` uses `db.WithEnvPath("GAMEDAY_ONSITE_DB")` (falls back to `GAMEDAY_DB`), while `cloud serve` defaults to `gameday_cloud.db`, overridable via `GAMEDAY_CLOUD_DB`.

`gorm.G[T](db)` used throughout for type-safe queries:
```go
teams, err := gorm.G[Team](db).Find(ctx)
```

`db.InsertOrUpdate[T](ctx, db, data)` performs upsert via `clause.OnConflict{UpdateAll: true}`.

`*db.DB` embeds `*gorm.DB`; use `.Raw()` to get the bare `*gorm.DB`.

### Embedded Assets

Each module embeds its own UI assets:
```go
//go:embed ui/*
var efs embed.FS
```

Templates live at `ui/p2/views/<module>/*.p2` (and `ui/p2/partials/` for shared fragments); the core server embeds `pkg/web/ui/*`.

### Template Injection (`tmpl.go:DoTemplate`)

Every template call via `DoTemplate` automatically injects:
- `user` — current `authware.User`
- `profile` — current `Profile`
- `navElements` — permission-filtered navigation
- `pageBase` — current request path
- `buildVersion` — `buildinfo.Version` (shown in the footer)

**Errors in templates**: pass errors to templates as `error` values (`pongo2.Context{"error": err}`), not `err.Error()` strings. pongo2 renders a value through `fmt.Stringer` and otherwise prints a `<T Value>` placeholder, which is what a plain `error` produced. `DoTemplate` runs `adaptErrors`, which replaces every top-level context value that is an `error` with its message as a **plain string**. It must be a string: pongo2 only autoescapes string-kinded values, and error messages often carry user input (form values, cloud response bodies), so a `Stringer` wrapper struct would render unescaped (XSS). An empty message becomes `"unknown error"` so `{% if error %}` stays true. A typed-nil error becomes `nil`. Values nested inside structs or slices are not adapted. JSON response bodies still use `err.Error()`.

**Map lookups in templates**: pongo2 cannot index a `map[uint]T`. A literal index (`{{ m.1.Name }}`) fails with "can't access an index on type map", and a variable key panics inside `reflect.Value.MapIndex` (string is not assignable to uint). Attach per-row state to the row struct via embedding instead — promoted fields keep resolving by bare name, so `{{ row.ID }}` and `{{ row.Name }}` still work while `{{ row.Clear.Total }}` reaches the new data (cf. `contestListItem`, used so the contest list never passes a `map[uint]X` to a template). Slice indexing (`{{ lst.0.Name }}`) does work; a two-variable `{% for k, v in list %}` over a slice is unreliable and should be avoided.

### Pagination (`util.go:Paginate`)

GORM scope: `db.Scopes(Paginate(r))` reads `?page=N&page_size=M` from query params (default: page=1, size=10, max=100). `PageParams(r)` returns the same clamped `(page, pageSize)` pair for use outside a GORM scope.

**gorm v1.31 generic gotcha**: `gorm.G[T](...)` re-sessions with `NewDB: true` internally, so WHERE/OFFSET/LIMIT applied to a raw `*gorm.DB` **before** `G[T]` are silently dropped. With the generic API, apply filters and paging through the chain itself: `gorm.G[T](db).Where(...).Offset((page-1)*size).Limit(size).Find(ctx)`.

**Admin team list** (`uiViewListTeams`, `modules/team`): server-side search + facet filters + pagination in one GET form. Query params: `?q=` (name/number `LIKE`), `division_id=`, `region_id=`, `role=`, `page=`, `page_size=`. `role` is a participation role token: `Standard` matches teams with no role (an empty or `NULL` `participation_role`), any other value matches that stored role exactly, and an absent or empty value applies no filter. The role select (`teamRoleOptions`) lists Standard, then the registered roles, then any role stored on a team that is not registered (imports keep unknown upstream roles verbatim), so every team stays findable. The `Count` (total) and paged `Find` share the same chain so they always agree; rows are ordered by `number ASC`. `filtersQS` is the full query minus `page` and is re-emitted on pager links (note: pongo2 HTML-escapes `&` in it, so the href shows `&amp;`). `q` is intentionally a simple `LIKE` (Option A) so it can be swapped for FTS5/typeahead later without a contract change; the roster query `ListTeams` does **not** use these filters.

### Schedule Generator Registry (`schedgen/common.go`)

Generators register themselves at init time:
```go
var generators map[string]GeneratorFactory
func RegisterGenerator(name string, factory GeneratorFactory)
func GenerateSchedule(gen string, cfg Config) (*Schedule, error)
```

`GeneratorConfig` providers (via `RegisterGeneratorConfig`/`GetConfig`) expose `MaxRounds`/`DefaultRounds`/`RoundsDynamic` for UI templating.

## Data Models

### Core (`pkg/web/`)

| Model | Fields | Purpose |
|-------|--------|---------|
| `User` | ID, Login (unique), Secret ([]byte), ProfileID | Authentication |
| `Profile` | ID, Username, Permissions ([]Permission) | Display name + permissions |
| `Permission` | ID, Module (string), Grant (string) | Module:Grant access control |
| `APIToken` | ID, Label, Prefix, Hash (unique, SHA-256 hex), CreatedAt, UserID (→ User) | Bearer token for API calls; plaintext never stored |

### Teams (`modules/team/`)

| Model | Fields | Purpose |
|-------|--------|---------|
| `Team` | ID, Name, Number (unique), DivisionID (→ Division), RegionID (→ Region), Role (ParticipationRole, column `participation_role`), Disabled | Team record |
| `Division` | ID, Name (unique), Static, NoCompact | Team grouping; `Static` divisions are built-in, others start at ID 100 (`DynamicDivisionStartID`) |
| `Region` | ID, Name (unique) | Geographic grouping of teams |
| `PackGroup` | ID, Name (unique), Order, BreakBefore, Members | One ordered block of the schedule for packing-aware generation |
| `PackGroupMember` | ID, PackGroupID, DivisionID (unique), Division, PackGroup, FieldID (*uint, nil = all pins) | Ties a division to one packing group; the unique index makes one-group-per-division a schema guarantee |

### Game (`modules/game/`)

| Model | Fields | Purpose |
|-------|--------|---------|
| `MatchPlacement` | Round, Match, Phase, Team, Field, Position, State, ContestID | Team assigned to a match slot |
| `MatchScore` | Score, MatchPlacement, GamePhase, Team, ContestID | Score record |
| `Config` | Field (ConfigField), Game (Game) | Tournament configuration |
| `ClockSettings` | ID (fixed 1), Duration, Hurry (time.Duration), Transitions (bool), NextMatch (int), NextMatchPhase (uint) | Match clock config singleton (file-sourced `Duration`/`Hurry`/`Transitions` + runtime next-match pointer) |
| `ActiveClock` | ID (fixed 1), StartTime, EndTime, HurryTime (time.Time) | Running clock state singleton; `HurryTime = EndTime − Hurry` |

**MatchState enum**: `Scheduled`, `Queued`, `Running`, `Scorable`, `Complete`, `NoShow`, `Disqualified`

#### Match Clock (`clock.go`, `clock_match.go`)

The match clock's timing is **self-contained**: it owns exactly two singleton rows (`ClockSettings`, `ActiveClock`, both fixed ID=1), and its start/cancel/auto-stop logic does not depend on `MatchPlacement` or schedules. Optionally, when `ClockSettings.Transitions` is enabled, the clock drives the `MatchState` of the match in the active phase (see **Match transitions** below); with the flag off it behaves exactly as before.

- **Config**: the setup file's top-level `clock:` section (`duration`, `hurry`, both `time.Duration` YAML strings, e.g. `"2m30s"`) is persisted to `ClockSettings` on setup submit (`setup.go`). A setup file without `clock:` leaves settings untouched.
- **Routes**: `/ui/mod/game/timekeeping` (`GET` page; `POST start`/`POST cancel`/`POST transitions`/`POST next-match`), all behind `RequirePermission(GAME:TIMEKEEPER)`. Nav entry "Timekeeping" (weight 79, between Schedule and Scorecards). The public display-only clock is `GET /ui/mod/game/clock` (unguarded, see Standalone display below).
- **Start**: valid only when configured (`Duration > 0`, `Hurry < Duration`) and no clock is running. When transitions are enabled the start first resolves a target match and applies the start transitions (below), so a failure there leaves no running clock behind. On success it sets `StartTime = now`, `EndTime = StartTime + Duration`, `HurryTime = EndTime − Hurry`, upserts the row, publishes `game.clock.start`.
- **Match transitions** (`clock_match.go`, behind `Transitions`): the clock drives the match states of the **active phase** (the `GamePhase` with `Active=true`; no active phase → start is rejected, transitions are a no-op). Only `Scheduled`/`Queued`/`Running` are driven; the post-run `Scorable` and the terminal `Complete`/`NoShow`/`Disqualified` are never touched.
  - **Target selection** (`clockMatchTarget`): the current match is the operator's pointer (`NextMatch`, applied only when `NextMatchPhase` matches the active phase) if that match still has a non-terminal placement, otherwise the lowest non-terminal match number; the next match is the lowest non-terminal match after the current one (0 when none).
  - **Start** (`applyClockMatchStart`): current → `Running`, next → `Queued`, and every other stale `Running`/`Queued` placement in the phase → `Scheduled` (one transaction). Each update is limited to `Scheduled`/`Queued`/`Running` placements, so a placement an operator finished before its match (marked `NoShow`/`Disqualified`, or scored) keeps its state instead of being pulled back to `Running`/`Queued` and then turned `Scorable` by the end of the run. The pointer then advances to `next` (cleared when there is no match after the current one).
  - **End** (`clockEndMatchTransition`, fired from the end-time timer): the `Running` placements of the match currently running in the active phase → `Scorable`. Only `Running` placements move, so a placement a referee scored mid-run stays `Complete`. Errors are logged and never fail the caller, matching the publish-and-never-fail posture of the auto-stop path.
  - **Cancel** (`clockCancelMatchTransitions`): every `Running`/`Queued` placement in the active phase → `Scheduled`; a missing active phase is a no-op.
  - **Setup file wins**: a setup file's `clock:` section is the source of truth for `Duration`/`Hurry`/`Transitions` on submit (`setup.go`); a re-upload resets those file-sourced fields but preserves the runtime `NextMatch`/`NextMatchPhase` override (set from the timekeeping page). `POST transitions` toggles the flag; `POST next-match` sets or clears (`0`) the pointer.
- **Auto-stop**: on start, two one-shot goroutine timers arm for `HurryTime` and `EndTime`. Each re-checks `activeClockStill` (re-read the row, `StartTime.Equal`) before acting, so a cancelled or replaced run never fires. At `HurryTime` → publish `game.clock.hurry`. At `EndTime` → conditional delete keyed on `EndTime` (auto-stop) + publish `game.clock.end`. Cancel does a conditional delete keyed on `StartTime` + publishes `game.clock.cancel` (payload adds `cancel_time`).
- **Expired = idle**: everywhere the clock is considered running only while `now.Before(EndTime)`, so a stale row left over from a crash or restart is harmless.
- **Events**: all four carry `start_time`/`end_time`/`hurry_time` (RFC3339 JSON); `game.clock.cancel` additionally carries `cancel_time`. Published via `ws.Bus()` when configured (nil bus → no-op).
- **UI**: `partials/clock.p2` is an includable ticking fragment (JS ticks at 100 ms). Contract: `running` (bool), `duration_ms` (duration in **milliseconds**), `hurry_ms`/`end_ms` (epoch **milliseconds**). Display: `M:SS` over one minute, tenths under one minute (`59.8`); red hurry styling once `now >= hurry`; on expiry the readout holds `0.0` for 5 s, then resets to the configured duration. `views/game/timekeeping.p2` renders the fragment plus a Start button (or Cancel button + confirmation modal) gated on `profile | hasPermission:"GAME:TIMEKEEPER"`, and (when configured) a "Clock match transitions" settings panel with the `Transitions` checkbox and the next-match number input. The input shows the match the next run will actually act on (resolved the same way a start resolves it: operator pointer, then lowest non-terminal match via `displayClockNextMatch`), not the raw stored pointer; it shows `0` when the clock has run off the end of the schedule.
- **Standalone display** (`uiViewClockDisplay`, `views/game/clock_display.p2`): the same fragment with `is_standalone`, a fixed full-viewport black screen for projectors and compositing. The readout is centered on its **ink**, not its box, for three reasons that each pushed it off center:
  - The status line ("Hurry!"/"Time") is `position: absolute` near the bottom edge. In flow, its reserved (usually empty) height pushed the digits up by half of it.
  - `centerInk()` measures the digits on a canvas in the readout's own font and translates the readout so their ink is vertically centered. A `line-height: 1` box centers the font's full ascent and descent, while digits run from the baseline to cap height, so they sat high by a font-dependent amount. It re-runs on resize and once fonts load.
  - `.clock-count` carries `padding-left` equal to its `letter-spacing`, because letter-spacing also trails the last character and shifted the digits left.
  - Measured with headless Chrome screenshots: within 2px of center at 1920×1080, 1280×720 and portrait 1080×1920. Before the fix it was about 78px high and 19px left at 1080p. What remains horizontally is the glyphs' own shapes (a `3` is narrower in its cell than a `0`).

#### Phase Score Stats (`schedule.go`, `advancement.go`)

A dedicated per-phase page surfaces the `PhaseScoreStats` values (min, max, average, and the min/max placements with their team, match, and field).

- **Route**: `GET /ui/mod/game/schedule/phases/{id}/stats` (onsite-only, inside the `/schedule` group), guarded by `GAME:ADMIN` via `GuardRoute`.
- **Handler**: `uiViewPhaseScoreStats` loads the phase, calls `PhaseScoreStats`, and renders `views/game/phase_score_stats.p2` with `phase`, `stats`, and absolute back-link paths (`backSchedule` → the per-phase schedule, `backPhases` → the phase list, both built from `m.basePath`).
- **Columns**: the table shows Statistic, Score, Team, Match, and Field. The min and max rows show the source placement's match number and field name (preloaded via `PhaseScoreStats`); the average row shows `-` for Team, Match, and Field.
- **Link**: the phase list page (`phases.p2`) shows a "Stats" button in the Actions cell for each phase that has a schedule, gated on `profile | hasPermission:"GAME:ADMIN"`.
- **Empty phase**: a phase with no scores renders `-` for each row (the template guards on `stats.MinPlacement.Team.ID`).

#### Phase Rankings (`schedule.go`)

A per-phase page showing the final scoreboard rankings of a frozen phase.

- **Route**: `GET /ui/mod/game/schedule/phases/{id}/rankings` (onsite-only, inside the `/schedule` group), guarded by `GuardLogin`: any logged-in user, no permission required.
- **Handler**: `uiViewPhaseRankings` refuses a phase that is not `Frozen`. Otherwise it calls `phaseRankingForPhase`, which calls `scoreboardRankings` once per division from `whenDivisions`: a single call with `""` for a phase that isn't division aware, one call per `team.Division` for a division-aware phase. Rankings therefore use the phase's configured `ScoreSummation` and `TieBreaker`, and ranks restart at 1 in each division. It renders `views/game/phase_rankings.p2` with `tables` (`[]PhaseRanking{PhaseID, PhaseName, Role, Division, Rows}`; divisions with no ranked teams are dropped) and the same `backSchedule`/`backPhases` links as the stats page.
- **Programmatic access** (`advancement.go`): `Module.PhaseRankings(ctx, role PhaseRole, frozenOnly bool) ([]PhaseRanking, error)` returns the rankings of every phase carrying the given role (via `phaseRankingForPhase`), ordered by phase ID. It queries with the string form `Where("phase_role = ?", role)` because GORM drops zero-value struct conditions, which would make the empty-role query match every phase. `frozenOnly` silently skips unfrozen phases (unlike the page handler, which hard-rejects). An unknown role yields an empty slice, not an error. `scoreboardRankings` and `resolveTies` stay unexported so callers cannot fetch rows that skipped tie resolution.
- **Tie resolution** (`resolveTies`): tied groups are ordered by the phase's `TieBreaker` and the whole board behind each reordered group is **renumbered**, so ranks stay strictly ordered by score: a resolved group of k teams expands the board by k−1 places and every later row shifts down by that amount (accumulating across groups). Rows a group did not reorder (cross-division singletons of a division aware phase, which are never compared) still share ranks with each other. `orderTiedGroup` sanitizes the breaker's answer — unknown, repeated, or omitted team numbers are dropped or appended — so a misbehaving breaker cannot drop a row from the board.
- **Columns**: Rank, Team (`number - name`), Score, Matches (score count). There is no pagination. A division-aware phase gets an `<h3>` division heading above each table.
- **Link**: the phase list page (`phases.p2`) shows a "Rankings" button right after "Stats" for each frozen phase, gated on `user.Identity` (logged in).

#### Scoreboard (`scoreboard.go`)

The fullscreen scoreboard (`GET /ui/mod/game/scoreboard`, onsite, unguarded, built on `fullscreen.p2` for a large display) polls `GET /ui/mod/game/scoreboard/data` with its own query string and pages through the result.

- **Query forms**: `?phase=<id>` picks a phase (otherwise the active one). `?division=<name or ID>` pins one division; `resolveScoreboardDivision` trims the value and tries the exact name, then the name ignoring case, then the numeric ID, and an unknown value answers a `message` naming it instead of an empty list. `?by=division` cycles through one table per division with scores (division ID order, empty divisions dropped) **whether or not the phase is division aware**, so near the end of a flat Seeding phase each division sees its own standings. `?division=` wins when both are given. Every per-division table comes from `scoreboardRankings(phase, division)`, which ranks after filtering, so ranks restart at 1 and `resolveTies` runs on the division's own rows.
- **Response**: `scoreboardDataResponse{hidden, message, phase, groups[]}`, each group `{division, rows[]RankingRow}` (`division` empty for the whole field). The phase name is always present, hidden scores included.
- **Title**: the page heads every slide with `<phase>` or `<phase> — <division>` plus a `Division N of M · Page P of Q` line. It exists because a board without `?phase=` follows the active phase: once the next phase was activated with no scores, an untitled board on `?division=Open` went empty and looked like a broken division filter.
- **Paging**: the JS flattens the groups into slides of 10 rows (dwell 750 ms per row, at least 2 s), shows them on one self-rescheduling timer, and refetches only after a full pass, so a division cycle is never cut off part way; a fetch failure keeps the last board. Cell padding is tightened so the title plus ten rows fit a 16:9 frame (checked at 1920×1080 and 1280×720).

#### Grid Cell Composition (`schedule_show.go`)

The grid schedule (`GET /schedule/phases/{id}`) is the most crowded printout, so what each cell says is composable from the URL.
- **Parameter**: `?show=` takes `number`, `name` and `dn`, comma separated or repeated (`?show=number,dn` = `?show=number&show=dn`), case- and space-insensitive. Unknown tokens are ignored, and naming nothing usable falls back to `name`.
- **Rendering**: elements always render in the fixed order number · name · DN (e.g. `1234 · Robo Rangers · D3`) whatever order the URL gives, so every printed grid reads the same. The DN element renders as `D` plus the roster number (`D1`, `D2`, …); the `N` is not literal, and the URL token stays `dn`. It is left off for a team with no roster.
- **Default is byte-identical**: with the default (name alone) `applyScheduleShow` leaves `scheduleRow.Labels` nil and the template renders `team.Name` as it always has. That is also what keeps the cloud detail page, which shares `schedule.p2` and never sets `Labels`, unchanged.
- **CSV**: `?format=csv` honours `?show=` too.
- **Driver numbers**: `scheduleSlot.DN` is set by `assignSlotDrivers` from the same `driverAssignerFor` the sheets and plates use. A slot's k is the team's count of earlier-match slots in the phase, so it matches the sheets. It is computed over the whole phase **before** the active phase's completed-match filter, so a DN never shifts as matches finish. A proposed (candidate) schedule rotates as the phase it is proposed for. `buildScheduleRows` carries `DN` into `scheduleRow.Drivers` (keyed like `Placements`).
- **Page chrome**:
  - A `noprint` Show form with Number / Name / Driver (DN) checkboxes, which re-emits `all`.
  - A printed `D1, D2, … = the roster number of the driver up for the match.` legend when DN is shown.
  - A `noprint` warning when DN is asked for but no rosters are available.
  - The form sits inside a `<div class="noprint">` because Bulma's two-class `.field.is-grouped` `display: flex` outranks `.noprint` on the form itself.

#### Team Schedule Sheets (`team_schedule.go`)

A per-phase printout of one compact schedule sheet per team, so an advance
chair can hand every team its own match list. Where the grid view is for
running the schedule, the sheets are for handing out: completed matches are
never filtered away, and each block starts a fresh printed page, so one
print job yields one sheet per team.

- **Route**: `GET /ui/mod/game/schedule/phases/{id}/teams` (onsite-only, inside the `/schedule` group), unguarded like the grid schedule page it sits beside.
- **Handler**: `uiViewPhaseTeamSchedules` loads the phase, gets the slots from the shared `phaseScheduleSlots`, builds the blocks with `buildTeamSchedules`, and renders `views/game/schedule_teams.p2` with `phase`, `blocks`, `noTeamMatch`, and `backPhases`.
- **Shared loader** (`schedule.go`): `phaseScheduleSlots(ctx, phaseID)` is the one query for a phase's placements (team + division, field, and position preloaded) that both the grid view and the team sheets build from. `scheduleSlot` gained `FieldName`/`PositionName` for the outputs that list slots linearly; the grid view derives names from its field/position columns and leaves them empty.
- **Blocks** (`buildTeamSchedules`): one `teamScheduleBlock{Team, Rows}` per team that actually has a placement, sorted by team number, rows in match order (the slots are sorted by match/field/position and walked match group by match group, so every team's rows come out ordered without a per-team sort). Each `teamScheduleRow` carries the one-based round, match, field name, that team's position name, and `Others`, the names of the other teams on the same field in that match, in position order — a team never appears in its own "playing with" column, and teams on other fields are left off, since a match number spans every field and those teams are playing a different match.
- **Columns**: R, M, Field, Position (the placement's position name through `capfirst`, as in every other view), Driver (only when a driver roster provider has rosters; see Driver Rotation under BEST), Playing With. Sheets always print portrait (never `schedule-wide`): they are narrow lists, not a grid.
- **One team per page**: `theme.css` forces `break-before: page` (plus the `page-break-before` alias) on every `.schedule-team-block` except the one the template marks `schedule-sheet-first` with pongo2's `forloop.First`, so the heading stays on the first sheet's page and no sheet asks for a break that lands on a blank page. The sheet's own table is `schedule-team-table`: auto layout, with the two `schedule-team-meta` columns asked for `1%` and their cells kept on one line, and the `schedule-team-players` column asked for `100%` — the meta columns end up as wide as their content and Playing With takes all the remaining page instead of sharing it out in equal fifths. Its cells are also the only ones left free to wrap, which is why the table overrides the grid's `overflow-wrap: anywhere` (a squeezed column would otherwise split a match number like `13` in two).
- **Reprinting one team**: `?team=<number>` (repeatable) narrows the page to those teams; a number that matches nothing leaves no sheet and says so (`noTeamMatch`). Non-numeric values are ignored, and with no `team` parameter every team with a placement gets a sheet.
- **Per-sheet identity**: each block header carries a `schedule-sheet-context` line naming the phase, hidden on screen (the blocks share one page header there) and shown by the print rules in `theme.css`, because a printed sheet travels alone once it is handed out.
- **Link**: the phase list page (`phases.p2`) shows a "Team Schedules" button next to "View Schedule" for every phase that has a schedule.

#### Contest Keying (`module.go`, `export.go`)

Schedule and scorecard rows are keyed to the contest this onsite server is handling, so a site's data can be pushed to the cloud under the right contest (see Cloud Game Push below).

- **Columns**: `MatchPlacement.ContestID` and `MatchScore.ContestID` (both `gorm:"index"`, auto-added by the existing `Migrate()` AutoMigrate). `ContestID = 0` means no contest is selected on the onsite server. `ScorecardValue` carries no `ContestID` of its own; it is reached through `MatchPlacementID` and inherits the placement's contest scope.
- **Source of truth**: the contest module's `OnsiteContest` row (the locally-selected contest). The game module reads it **directly by table name** through a minimal local struct (`onsiteContestRow`, `TableName() = "onsite_contests"`) rather than importing the contest module, because the contest module already depends on the game module and a reverse import would create a dependency cycle. `selectedContestID` is best-effort: it returns the lowest-ID row, or `0` on any error (e.g. a cloud-scope server that never ran the contest module's migration), so a missing table never blocks schedule creation or score entry.
- **Stamping sites** (all three read the placement's or the selected contest's ID at creation time): the schedule preview (`uiViewPhaseSchedulePreview`, `schedule.go`) stamps `ContestID` on every candidate `MatchPlacement`; the scorecard submit (`uiViewScorecardSubmit`, `scorecard.go`) mirrors `placement.ContestID` onto the new `MatchScore`; the debug score generator (`DebugGenerateScores`, `debug.go`) does the same.
- **Export** (`ExportContestData(ctx, contestID)`, `export.go`): returns the contest's placements as portable `ContestPlacement` rows (round, match, phase ID + name, team ID + name, field, position, state, score, and scorecard `Values`), ordered by round, match, field, position. Placements without a score or values carry zero values and empty slices; an unknown contest ID yields an empty slice, not an error. This is the source for the cloud push (see Cloud Game Push below).

#### Division Awareness (`module.go`)

`Module.DivisionAware()` reports whether any `GamePhase` row has `DivisionAware: true` (a missing or unreadable phase table is treated as not division aware). It is the single source of truth for whether the game is division aware and drives the BEST module's BEST Award (see BEST below): it is ranked per division when any phase is division aware, otherwise as a single overall ranking. The judged category awards are always overall.

#### Clearing Contest Data (`cleardata.go`)

The game module implements `modules.ContestDataClearer` for the contest screen's Clear Data action (see Clearing Contest Data below); the cloud push tables are the only contest-keyed data it owns.

- `ContestDataCounts(ctx)` answers for **every** contest in two grouped `Raw(...).Scan(...)` queries (the generic `gorm.G[T]` cannot scan non-model rows), one over `cloud_match_placements` and one joining `cloud_scorecard_values` through their placement, because values carry no contest key of their own. Labels are `match placements` and `scorecard values`.
- `ClearContestData(ctx, tx, contestID)` deletes the values first and the placements second — Postgres enforces the foreign key and SQLite does not, so the ordering is only observable on Postgres — through the caller's `tx` so the cross-module wipe is atomic, and returns the number of rows removed. Contest 0 ("no contest selected") is refused with `errNoContest`.
- Both methods sit behind a `Migrator().HasTable(&CloudMatchPlacement{})` guard, so a database that has not reached the cloud tables' migration contributes no rows and no error rather than failing the contest list page.

#### Phase Suppression (`when.go`)

A phase's `Suppress` expression (authored contract in `AUTHORING_GAMES.md`) decides whether the round can be generated at all. `m.phaseSuppression(ctx, phase, phases, phaseComplete, teams)` evaluates it once per division the phase runs on (`whenDivisions`) and returns a `phaseSuppression` verdict: the divisions whose condition held (`suppressedDivisions`), whether that set covers **every** division (`fully`), and the configured `SuppressMsg`. A division-aware phase stays schedulable while at least one division is unsuppressed, and its teams are excluded from the round; only a `fully` suppressed phase is taken away from the operator. The rule used to be **any-of** — suppression for one division hid the button and refused the actions for the whole phase — which stranded a Wildcard that exactly one small division (or the always-seeded zero-team `Open` division) was locked out of, with no way to generate it at all.

- **Three enforcement points, one verdict**: `whenStates` (the phase list's Generate control plus the `whenMsg` help line, which names the out divisions while the skip is partial), `whenGate` (select-teams / preview / accept — blocks only on `fully`, and returns `(bool, phaseSuppression)` so the caller that goes on to schedule knows whom to leave out), and the generation path itself. All of them measure against `m.suppressionSnapshot(ctx)` (phase rows plus `phaseCompletionStates` in one load) so a gate and the scheduling behind it cannot disagree.
- **A suppressed division does not play the round**: `teamsExcludingSuppressedDivisions(teams, sup)` drops those teams by `Division.Name` (a no-op when nothing is suppressed). Select-teams feeds the result to the picker list, the match-width options, and `runAdvancementFilters`; preview drops them **before** `schedgen.Config.Teams` so the team count, round counts and `Validate()` cover only teams that actually play. The picker renders an info notification listing the skipped divisions (`suppressedDivisions` context value from `suppression.noteFor`) and `whenGate` logs the partial case at `Info`, so a partial skip is never silent.
- Verdict phrasing lives on the type: `note()` (phase-row help — the message alone when fully suppressed, `"Beta, Open: <msg>"` while partial), `noteFor(division)` (one line per skipped division, `""` spelled as "the whole field"), `reason()` (the message, falling back to "this round does not run" for a phase that suppresses itself without explaining), and `names()` (sorted, for logs).

#### Advancement Filters (`advancement.go`, `filters.go`)

`runAdvancementFilters` runs a phase's filters in order against one shared candidate pool. An exclude filter's removals join a blocklist that is stripped from the field every later filter sees. Each filter gets an `AdvancementFilterContext`:
- `Roster` is the enabled roster scoped to the field being scheduled: the whole field's roster on a whole-field pass, or only that division's teams on a division pass of a division-aware phase (`rosterForDivision`, `when.go`). `len(Roster)` therefore means the same thing in a `SliceExpr` as in a phase `Suppress` or filter `When` expression, and answers for the division being scheduled rather than the whole field.
- `Remaining` is the roster minus the blocklist, and `Scoreboard` is filtered the same way. Division-scoping `Roster`/`Remaining` is also what keeps a roster-sourced filter on a division-aware phase from selecting other divisions' teams or repeating every determination on each per-division pass (the select-teams screen runs the filters once per division).
- Filters that select from the roster use `sctx.Pool()` (which returns `Remaining`, or `Roster` when `Remaining` is unset), never `Roster` directly, so a blocked team cannot be re-advanced.

**ParticipationRole filter** (`filter_participation_role.go`): selects teams by their `team.ParticipationRole` (see Participation roles above). The rule is a comma-separated list of role tokens (e.g. `"Exhibition,NonAdvancing"`; `Standard` names the empty role); blank parts are ignored but a rule naming no role, or an unregistered token, is a hard error from `Apply`. It works at any `SelectFrom` (roster-sourced or scoreboard-fed) and mirrors `Roster`'s include/exclude semantics, with per-team determinations reading `Team has participation role "<role>"`. The canonical usage keeps exhibition and non-advancing teams out of an advancing phase: `{Filter: ParticipationRole, Rule: "Exhibition,NonAdvancing", Mode: exclude}` — and nothing bites unless a phase configures it.

A phase only counts as complete once it has at least one finished placement, so a phase that would schedule zero teams must be suppressed (`Suppress`). A filter reading from a **suppressed** source is then skipped automatically (**derived source suppression**: `sourceSuppressed` / `suppressedFilterSources`, `advancement.go` — for the division being scheduled, the source's own `Suppress` is evaluated with `whenSuppressed`): treated exactly like a `When`-false filter — it adds nothing, blocks nothing, produces no determinations, and is not required for readiness — so an author no longer has to mirror a source's threshold into a `When` on every consumer. An explicit `When` is still honored for other gating (a *fallback* filter should keep one so it does not double-advance while the source runs), and `When: true` cannot resurrect a filter on a suppressed source. The select-teams page surfaces an info notification naming each suppressed source and its `SuppressMsg` (`suppressedSources` context value), so a derived skip is never silent. `test_data/byte2bite.yml` demonstrates it: its Semifinals `WildcardWinner` filter carries no `When` at all, so it is skipped exactly when the `Wildcard`'s `Suppress: "len(Roster) <= 8"` skips the source (and the Semifinals then take the whole field through a `TopSeeding` `SliceExpr` that widens to `len(Roster)` at 8 or fewer).

**Readiness** (`filters.go`, `advancement.go`): `AdvancementFilterReadiness` is an optional interface (the `awardDiagnoster` pattern) an `AdvancementFilter` may implement to answer "can I produce a correct answer right now" — never "will I select anyone". `CanRun(ctx, *AdvancementFilterContext) (bool, string, error)` returns a verdict plus an operator-facing reason; a filter that does not implement it is always ready, and a `CanRun` error is treated as not-ready with the error message as the reason. `phaseSchedulable` builds the verdict `AdvancementReadiness{CanRun, Reasons}`: it collects **all** blockers (a missing/unfrozen source phase names the source by name; a filter's own not-ready verdict names the rule), skips filters that would not run for any division entirely (`When`-false **or**, by derived source suppression, reading a suppressed source **or** an entire division the phase being scheduled is itself suppressed for, since no filter runs there — `phaseSuppression` is evaluated once up front and `ownSup.suppressed(division)` skips that pass), and never asks `CanRun` when the source phase already blocks (the filter would read an empty board). Readiness is measured with `filterContext(teams, board, nil, "")` — an empty blocklist, whole-field board (`division == ""`) — via the same `filterScoreboard`/`filterContext` builders `runAdvancementFilters` uses, so measured field and applied field are built identically. The BEST `NotebookAdvancement` implements it: not ready until any in-scope team (scoped by the shared `notebookScope`) has a `notebook` (index 0) score.

**Rule lint** (`filters.go`, `lint.go`): `AdvancementFilterRuleLint` is an optional interface (same pattern as `AdvancementFilterReadiness`) for filters whose `Rule` carries machine-read data. `LintRule(rule string) error` validates a rule with no database or scoreboard; `LintConfig` calls it after the filter-registration check, so a malformed rule (an empty role list or a typo in a role name) fails `debug game lint` instead of the first schedule generation that runs the filter. A filter that does not implement it has its rule accepted as-is. `ParticipationRole` implements it over the same `parseParticipationRoleRule` its `Apply` uses, so lint and runtime can never disagree.

**Simulation lint** (`lint.go`, `lint_simulate.go`, `debug_game_lint.go`): two watchdogs beyond static checks. **Typed expression compile**: `compileExpr` compiles each expression with `expr.Env(...)` and an expected result type — `Suppress`/`When` against `WhenContext{}` with `expr.AsBool()`, `SliceExpr` against `&AdvancementFilterContext{}` with `expr.AsInt()` (the pointer mirrors how `ScoreboardAdvancement` passes the context at runtime) — so unknown identifiers (a `len(Rosters)` typo) and wrong result types fail lint instead of the first schedule generation. **Size-sweep simulation**: `LintSimulation(c) ([]error, []string)` returns problems plus informational notes, and `debug game lint` runs it only when `LintConfig` is clean (unless `--quick` skips it). Sweep sizes are every integer literal in the file's `Suppress`/`When`/`SliceExpr` expressions plus their neighbors, unioned with 1–3 and capped at 128 (`lintSimRosterCeiling`; a file mentioning a larger size adds a problem naming the unverified sizes). For each size, a throwaway SQLite DB (`db.New(db.WithPath(tempdir))` + `AutoMigrate` of the team and game tables — not `db.DB.Migrate`, whose wrapper is latently broken) is seeded with one division, one region, and N teams, and the phases are installed with operating state cleared (`Active`/`Frozen`/`HideScores` false, `DivisionAware` forced false — per-division sweeps are a follow-up — `TieBreaker` stripped, since tie-breakers query other modules' tables and synthetic scores are distinct anyway). The chain is then played in `phaseSequence` order through the **real** `phaseSchedulable`, `whenSuppressed`, and `runAdvancementFilters`: a phase that produces entrants is "finished" by synthesizing one `MatchStateComplete` `MatchPlacement` plus one `MatchScore` per entrant with distinct descending `(n−i)*100` scores, then frozen. Findings: **degenerate** (a filter yields exactly one entrant at size ≥ 2 — the exactly-8 wildcard signal), **no-entrants** (a phase with filters configured yields zero at every reachable size → can never complete; the phase and its transitive dependents are then skipped so the root cause is not cascaded), **runtime** (an expression crashes on a size), and **wedge** (only the two structural readiness reasons — "must be complete and frozen first" / "no longer exists"; a filter's own `CanRun` verdict downgrades to a note because synthetic data cannot speak to it). Identical findings merge across sizes by digit-masked key and render once as "at roster size(s) …". Filters implementing `AdvancementFilterReadiness` (e.g. `BESTNotebook`) are temporarily swapped for a structural stand-in (a SliceExpr count off the board order, or `Pool()` by team number when roster-fed) so the absence of synthetic BEST scores cannot hide a boundary; each substitution is named in a note and the registry is restored afterwards. Phases whose include-mode `ParticipationRole` filter names a non-`Standard` role are noted-and-skipped with their dependents (synthetic teams carry no roles); exclude-mode role phases are simulated. `LintRedundancyNotes(c) []string` (always on, no DB) flags a filter `When` whose `SelectFrom` source phase carries a `Suppress` as the now-redundant legacy mirror under derived source suppression. Notes print as `note:` lines and never affect the exit code; only problems do.

**Enforcement** (`schedule.go`): `scheduleGate` runs inside the select-teams, preview, and accept handlers and renders `views/game/schedule_blocked.p2` (reason list + "Generate manually anyway" link) when the verdict is negative. The operator escape hatch is `override` (query or form field, read via `r.FormValue`): it skips the gate and unlocks the manual team picker (`manualEnabled`); the preview template re-emits it as a hidden field in the accept form so it survives the relative-URL post. `phaseSequence` is a Kahn topological sort over the `SelectFrom` dependency graph (ties on phase ID; a cycle logs a warning and falls back to ID order, never hangs) and drives `uiViewPhaseList`'s `nextPhase` map (picked by `nextPhaseUp`): **only the next phase up** gets a Generate Schedule control — enabled when ready, or a `<span class="button is-disabled" aria-disabled="true">` with the joined reasons in `title=` and a `<p class="help">` line when not (no `pointer-events: none`, which would suppress the native tooltip; the CSS lives in `theme.css` because Bulma 1.0.4 ships no `button.is-disabled` and no tooltip). The sequence is presentation-only — readiness, not sequence, is what the server enforces.

**Proposed schedule** (`showsProposal`, `schedule.go`): a previewed schedule lives under `CandidatePhase` (99) until accepted or replaced by the next preview, and the placements record no target phase. The phase schedule page (`GET /schedule/phases/{id}`, unguarded like any schedule page) shows that candidate, headed `(Proposed)` with a warning notification, when the phase has no placements of its own, a candidate exists, and the phase is the one `nextPhaseUp` picks — the only phase a preview could have been for without an override. An Accept form (`{id}/accept-schedule`, through the same gates as the preview's) is shown only to `GAME:SCHEDULE`. The phase list adds a `View Schedule (Proposed)` button beside the next-up phase's Generate control while a candidate exists, so a proposal can be reviewed after its preview page is gone.

#### Video Plates (`plates.go`, `field_plates.go`)

Plates are full-screen graphics captured as browser sources and composited into a video stream, in one of three render modes (see Render modes below). Only the operator-facing index (`GET /ui/mod/game/plates`, onsite-only, unguarded, a permission-less "Plates" nav child) is linked from the menu; the plates themselves are unlinked and unauthenticated so a production machine can open them directly. Every plate kind lives under the `/plates` namespace: the index renders one section per kind and each kind gets a sibling route group, handler file, and template whose names contain the kind word. New kinds follow the field plates' convention (`uiView<Kind>Plate…` handlers, `/plates/<kind>/…` paths, `<kind>_plate.p2` templates) so kinds never collide.

- **Field plates** (`/plates/field/{id}` page, `/plates/field/{id}/data` JSON poll): one lower-third per field showing the teams of the field's current match, each name bar filled with the position's alternate color (`FieldPosition.Color2`) with `color: black` (the scorecard convention; readable on the tints and stable under dark mode). Layout: field name left-aligned, position name bars right-aligned; the bar is locked to the absolute viewport, flush against the bottom and expanded to each edge (`bottom:0; left:0; right:0`).
- **One baseline across the bar**: the field box and the position boxes share a single CSS rule carrying `font-size: 1em`, one `line-height`, and one padding, and none of them overrides the bar's `align-items: stretch`, so their tops stay level and the one line of text in each box lands on the same baseline. The field name is differentiated by `font-weight: 700` alone. Enlarging one box (a `font-size` override) or centering it (`align-self`) breaks the shared baseline, which reads as a ragged lower third on camera; `align-items: baseline` is not the fix, because it stops the boxes stretching and makes the colour band ragged at the bottom edge instead.
- **Fitting long names**: every text in the bar (and its em-based padding, gaps, and shared `line-height`) hangs off the bar's single `font-size` (base `2.75vh`), so a one-shot JS measure computes the row's natural width at base and, when it exceeds the viewport, sets the bar font to the exact fit ratio — clamped at a `0.6` floor, re-run on every render and on window resize (the last payload is kept for the re-render, and the server-painted first bar is fitted at load). Below the floor, flex shrinking plus `min-width: 0` + `text-overflow: ellipsis` collapses names with an ellipsis rather than clipping them at the frame edge, so the graphic can never overflow the key area.
- **Match plate** (`/plates/match` page, `/plates/match/data` JSON poll): the active phase's current match number dead-center on the viewport (a `44vh` `match-number`), with the phase name beneath it at `7.75vh` (ellipsised past `90vw`). `matchPlateCurrent` follows the match clock, not the scorecards: the match with a `Running` placement while a run is on, otherwise the clock's next target (`computeClockTargets` with `clockNextMatchOverride`, the same resolution the timekeeping page and queue plates use). `Scorable` is ignored, so a match whose run ended but whose scorecards are not in yet never holds the plate back while the clock runs later matches; no active phase or no remaining match leaves the page pure black. The route carries no ID on purpose — there is one match plate per server and it follows the active phase, so production never reconfigures it between phases. The JSON payload is `matchPlateData{current, phase, round, match}`.
- **Queue plates** (`/plates/queue/{offset}` page, `/plates/queue/{offset}/data` JSON poll): the call-queue screen, naming the teams that should be present for one upcoming match. It covers the whole active phase rather than one field, because a match's teams are called to a single queue area regardless of the field they will play on: the plate puts the offset caption and the match number (`MATCH` plus a `6.5em` number) up top with the phase and round beneath, then one row per field with the field name and a box per position holding the team number over its name, filled with the position's `Color2` and `color: black` like the other plates. Segments share each row's width (`flex: 1`), so a two-position field gets two wide bars and a four-position field four narrower ones. `queuePlateFor` groups the match's placements by field (ID order) and position (schedule order), so rows never shuffle between polls. The same fit technique covers the whole graphic: one measure pass takes the widest field row against the viewport and the stack against the height, scales the single `font-size` to fit down to the `0.6` floor, and lets `nowrap` + `text-overflow: ellipsis` take over below it. Measured in headless Chrome: a 4-field 4-position queue of 27-character names fits with room to spare at 1920×1080, 1280×720 and 800×450, and even a deliberately absurd 6×4 queue of 40-character names stays inside the frame.
- **Queue offset rule** (`queuePlateTarget`): offset 1 is the match whose teams should be in the queue area *now*, offset 2 the match after that, and so on. The reference is the clock's own target for the next run (`computeClockTargets` with `clockNextMatchOverride`), *not* the field and match plates' "lowest non-terminal" rule: a clock run advances the pointer past the match it started, so while match N runs the pointer sits on N+1, which is the Queued match plate 1 should name. Deliberately following the timekeeper rather than the placements is what keeps the queue agreeing with the timekeeping page when the operator jumps the pointer, and it inherits the clock's sharper edges: `nonTerminalMatchNumbers` ignores `Scorable`, so the queue steps up the moment a match ends instead of waiting for the scorecard. With no pointer (a site that never runs the clock) the auto rule resolves to the lowest unfinished match, and each scored match moves the queue forward one. An offset that steps past the end of the phase, a phase with no matches left, or no active phase is `(nil, nil)` → pure black, per the usual plate contract. `queuePlateLabel` captions offset 1 as `IN QUEUE` and deeper offsets as `IN QUEUE N BACK`, so two queue screens in the pit never look alike; `queuePlateOffset` rejects `0`, negatives and non-numbers (internal error page from the plate, JSON `400` from `data`) rather than silently falling back to offset 1.
- **Current match rule** (`fieldPlateCurrentMatch`): the lowest match number in the active phase with at least one non-terminal placement on that field (`MatchState.Scored()` — the same terminal set `buildScheduleRows` uses); segments are ordered by `(Match, PositionID)`. A missing active phase or no remaining match is `(nil, nil)`, not an error: under the key black is transparent, so an idle plate must render pure black rather than stale text.
- **Render modes** (`plateMode`, `plates.go`; shared CSS in `partials/plate_modes.p2`, included inside each plate's own `<style>`): one query parameter picks how a plate page draws, and the plate's `<html>` carries `plate-mode-<mode>`. The data routes are the same in every mode.
  - **Keyed** (default): the graphic on pure black, for a luma key. A luma key cannot tell the background from black that belongs to the graphic, so the black team names on the position boxes key out with it.
  - **Transparent** (`?bg=transparent`): `html` and `body` lose their background. OBS takes the browser source's alpha, so nothing is keyed and black text survives as drawn.
  - **Matte** (`?matte=1`): the key signal for a hardware switcher's external (key + fill) keyer. All text turns `#fff !important`, and every solid box (the `plate-solid` class, carried by `plate-segment`/`queue-segment` in both the server-painted markup and the JS re-render) becomes `background-color: #fff !important`. That beats the inline position colour, so black text never cuts a hole. Opacity and anti-aliasing are kept, so the matte is the fill's alpha. Pair it with the keyed page as the fill and set the keyer to pre-multiplied, since the fill is drawn over black. `matte` wins over `bg=transparent`, because a matte must be black everywhere else.
  - **Fill and matte stay in step**: every plate schedules its polls with `nextPoll()` (the remainder of the 5 s period on the wall clock) instead of a flat 5 s. Two browser sources on one machine therefore fetch and change on the same tick, rather than up to 5 s apart, which would leave the key cutting the previous match. Both must also run at the same size, since the fit-to-width scaling depends on the viewport.
  - Verified with headless Chrome screenshots of live data: the queue and field mattes leave no hole under any position colour, and a transparent render (`--default-background-color=00000000`) has alpha 0 on the background and is opaque wherever the matte is white.
- **Keying constraints**: `field_plate.p2` and `queue_plate.p2` are standalone HTML documents — they extend no base template and load no `/static` assets, because Bulma's body background is never pure black and `prefers-color-scheme: dark` renders `#363636`, which breaks the key. The background is pinned with `html,body{background:#000}`. The server paints the current match for the first frame; inline JS then polls the `data` route every 5 s (`window.location.pathname` + `/data`), removes the graphic on `current:false`, and keeps the last render on any fetch failure, so a blip never flashes the plate to black. Polling rather than the event bus because no placement events are published (the bus carries only `game.clock.*`).
- **Data contract**: `fieldPlateData{current, field, round, match, segments[]}`; a segment carries the position name, its raw hex `color` (Color2, unprefixed) and an optional `team{number,name}`. A queue plate answers `queuePlateData{current, phase, label, offset, round, match, fields[]}`, each field row carrying its name and its own `segments[]` in the same segment shape, so one renderer handles both. A queue plate's `team` additionally carries `driver{number, name},omitempty` — the driver up for that match (see Driver Rotation under BEST), rendered as a `queue-team-driver` line under the team name. Errors use the guards' `{"error": …}` JSON shape: a bogus field ID yields a JSON 404 from the `data` route and the internal error page from the plate page, a bad queue offset a JSON 400. `fieldPlateField` carries an explicit zero-ID guard because `Where(&Field{ID: 0})` silently drops the condition.
- **Index** (`uiViewPlates`): one row per field (sorted by ID) with the current match number or `&mdash;` when idle and Open, Transparent and Matte buttons (`target="_blank"`, the latter two adding `?bg=transparent` / `?matte=1`; every plate row in every section carries the same three), a Match Plates section with a single active-phase row and its Open link, and a Queue Plates section linking offsets 1–3 (`queuePlateIndexCount`) with the match each currently names; deeper offsets stay reachable by editing the URL, since production rarely calls more than three matches ahead. Diagnostics are fine here since the index is an operator page, not a keyed source. Field rows travel as the embedded `fieldPlateIndexRow{Field; Current int}` (pongo2 cannot index a `map[uint]T`).

### BEST (`modules/best/`)

Optional module; the cloud scope is declared but **inert** (`New("cloud", ...)` mounts no routes or nav and registers no permissions, tables, filter, tie-breaker or driver provider, and `Migrate` is a no-op, so `GAMEDAY_MODULES=best` on a cloud changes nothing yet; the `init()` vocabularies are unaffected). Tracks non-match "BEST" scores per team and computes awards from them.

| Model | Fields | Purpose |
|-------|--------|---------|
| `ScoreType` | ID, Key (unique), Name, Max, Order | Score category (table `best_score_types`) |
| `TeamScoreValue` | ID, TeamID, ScoreTypeID, Value, SetAt | One team's value in one category; unique on (TeamID, ScoreTypeID) (table `best_score_values`) |

`Migrate()` seeds the four default categories (idempotent get-or-create, updates drifted Name/Max/Order): notebook (Max 300, Order 1), marketing (250, 2), poster (100, 3), video (100, 4).

**Scores page** (`scores.go`, `GET /ui/mod/best/scores`): a whole category judged below 33% of its maximum is almost always scores recorded on the wrong scale, so the page warns about it. `lowScoreCategories(rows)` returns a `lowScoreWarning` (Name, Max, Threshold, Scored) for each category that has at least one entered score whose highest score is under 33% of `Max`; `belowLowScore` compares by cross-multiplication so a score of exactly 33% is never flagged. Categories are keyed by column index seeded from the widest row (with `nil` placeholders for unusable maxima), never from the scored cells alone — otherwise a team whose only score sits in a later category lends that category's identity to the earlier columns it left blank, duplicating one warning and dropping another. Categories with no scores yet stay silent, so the warning cannot appear before judging starts. `uiViewScores` passes them as `low_scores` and `scores.p2` renders one `notification is-warning is-light` per category above the table, with both numbers (`Max`, `Threshold`) through `floatformat:2` so raw float32 output never leaks into the text.

**Awards** (`awards.go`, `GET /ui/mod/best/awards`, `BEST:ADMIN`-guarded; "Awards" nav child):
- **Registry**: `awardDefinitions()` returns the `[]Award` (best, game, notebook, marketing, poster, video, in display order). An `Award` is declarative: `Key`, `Name`, `Description`, a candidate source, `DivisionAware`, `Order`, and `PodiumRanks` (how many places show inline before the rest collapse into the expandable full ranking; zero means the default 3). Adding an award is appending one `Award`; a new metric is a new `Scorer` (`Score(ctx, teams) (map[uint]float64, error)`, a team absent from the map is ineligible). The engine, handler, and template are shared by every award. The category scorer, `bestCategoryScorer`, scores a team by its `TeamScoreValue` in one category.
- **BEST Award** (`best_award.go`, key `best`, `Order` 0): the 1000-point composite of rules §5 — notebook (300) + marketing (250) + poster (100) + video (100) + Robot Performance (250). `bestAwardScorer` sums the judged values through `scoreBuffer` and adds the derived Robot Performance points. All five components are required for consideration: a team is eligible only when every component is *present* (an absent value, not `0`), so a team missing any one is absent from the map no matter how many points it earned; `Disabled` teams are never eligible. The award rides the shared engine, so division grouping, the canonical tie-break chain, and the podium split all apply unchanged.
- **Robot Performance** (`performance.go`): the fifth component is never a `ScoreType` — it has no row, no migration, no scores-page cell, and no CSV column, because it is recomputed from live results on every read. `performanceFromSeeding.Points` reads `GameModule.PhaseRankings(ctx, game.RoleSeeding, true)` and maps each team's rank linearly from `performanceMax` 250 (rank 1) to `performanceFloor` 25 (last place), rounded to whole points (`performancePoints`; a one-team field earns 250). The phase's own `ScoreSummation`/`TieBreaker` decide the ranking, and the first `Seeding`-role phase by ID wins. `performanceTable.State` distinguishes `ready` / `notFrozen` / `noPhase` / `noGameModule` (an empty frozen-only result is re-queried with `frozenOnly=false` to tell "not final yet" from "no such phase"), which the awards page turns into an explanatory note. **Grouping follows the award**: Robot Performance is ranked the same way the BEST Award is given out. `awardDefinitions` passes the award's `DivisionAware` (the game module's `DivisionAware()`) as `performanceFromSeeding.byDivision`. When the award is overall (no phase is division aware) every team is one field and only the contest's top team earns 250. When the award is per division, `derivePerformance` regroups the rows by `row.Team.Division.Name`, because a `Seeding` phase that is not `DivisionAware` yields one field-wide table (see `whenDivisions`), which would rank a small division's best team behind the whole field. The regroup is a no-op for a division aware phase. In both cases the local rank advances only when the phase's rank changes — no tie is ever invented or broken — and points use the group's own N. `SplitByDivision` records when a flat phase was split and is surfaced as a note.
- **Eligibility diagnosis** (`awards.go`): `awardDiagnoster` is an optional interface a `Scorer` may implement to explain which candidates it excluded and why. `computeAwards` calls `Diagnose()` after a `Scorer` returns and stores the result on `awardResult.Diagnosis`, plus `Diagnosed` as the template-visible flag (pongo2 cannot test a nil pointer for truth: a pointer kind is not one `IsTrue` handles, so templates must branch on `Diagnosed`, never on `Diagnosis`). `awardDiagnosis` carries `Notes` (rendered as warning notifications), `Components` (one `diagnosisColumn` per component, `Header` like `Notebook /300`), and one `candidateRow` per non-disabled team with its `Cells` (2dp, `—` when absent), `Missing` names, and `Ready`. `awards.p2` renders it as an expandable Eligibility table and shows "No team has completed all five components yet." when nothing is rankable; `scores.p2` carries a footnote that its Total covers the judged categories only.
- **Game Award** (`game_award.go`, key `game`, `Order` 1, `PodiumRanks` 4): the second candidate source, the `Ranker` interface (`Rank(ctx, teams) ([]RankedGroup, error)`), for awards whose places are decided elsewhere rather than by a BEST score. `finalPhaseRanker` reads the frozen phase carrying `game.RoleFinal` through `GameModule.PhaseRankings`, so places are the finals' own ranks (that phase's `ScoreSummation`/`TieBreaker`) and are never re-ranked with the BEST tie-break chain. The award is simply 1st through 4th place, rendered with plain numeric ranks like every other award; all four show inline. A division aware final yields one group per division that has ranked teams, following the phase's own division split rather than the contest-wide `DivisionAware()` flag; an unfrozen or absent final yields no groups, and a `Ranker` ignores `DivisionAware` because it names its own groups. `computeAwards` feeds a `Ranker`'s groups straight into the shared `awardGroup` shape (entries within `PodiumRanks` become the podium).
- **Division-awareness**: only the BEST Award and the Game Award can be given per division. The BEST Award's `DivisionAware` is driven by the game module's `DivisionAware()` method (see Division Awareness above): ranked per division when any `GamePhase` is division aware, otherwise a single overall ranking. The Game Award is a `Ranker` and follows its final phase's own division split. The four judged category awards (notebook, marketing, poster, video) never set `DivisionAware`, so they are always one "Overall" ranking across the whole contest, even in a division-aware game; the awards page says so in its intro line. The best module reaches the game module through a local `GameModule` interface type-asserted from `deps` (nil-safe: a missing game module falls back to overall ranking), and declares `Dependencies: ["game"]` in `init.go`.
- **Ranking** (`computeAwards`): candidates are grouped by division name when division aware (teams with no division land in an "Unassigned" group; the non-division-aware path is one "Overall" group). Within a group, teams sort by primary score, then the canonical tie-break chain notebook → marketing → poster → video (higher first), then team number (ordering only, never breaks a rank tie). Ranking is dense: co-winners (tied on primary and every tie-break value) share a rank and the next distinct rank is previous + 1. Each group exposes `Podium` (ranks ≤ 3, co-winners included), `Complete` (full ranking), and `More` (Complete extends past the podium).
- **Driver Rotation** (`drivers.go` here, `modules/game/drivers.go`): BEST teams bring a roster of drivers who take turns in roster order, a rotation that carries on across phases. Drivers have no identity beyond their roster number; a name is cosmetic.
  - **Beta, off by default** (`EnvDrivers` = `GAMEDAY_BEST_DRIVERS`, read once in `best.New()` through `driversEnabled`, `strconv.ParseBool` after trimming; an unrecognised value logs a warning and stays off). Off, the module mounts no `/drivers` routes (404), shows no Drivers nav child, and registers `nil` as the roster provider, which is all it takes to remove drivers from the sheets, the grid's `?show=dn` and the queue plates, since the game module degrades to no driver output without a provider. The tables are still migrated and `BEST:DRIVERS` still installed, so turning the beta on later finds both in place. Tests build the module with it on (`newTestModule`), or choose with `newTestModuleDrivers(t, enabled)`.
  - **Model**: `TeamDriver{ID, TeamID, Number, Name, Inactive}` (table `best_team_drivers`, unique on `(TeamID, Number)`), one row per driver rather than a count so names can be added without a schema change. `Number` is the driver's **wristband number and is permanent**: no edit renumbers a driver, and Add never reuses a number. `Name` is stored blank when not supplied; `DisplayName()` computes the `Driver #N` fallback at read time. The rotation is the **active** drivers in number order; an `Inactive` driver keeps their row and number and is skipped. The provider's `TeamDrivers` returns active drivers only, and the list page marks inactive ones `(inactive)`.
  - **Default of 5**: a team with no stored rows *is* drivers 1..`defaultDrivers` (5), unnamed (`defaultRoster`), in the provider, the list page and the per-team page alike, so every team — including ones imported after the module loads — rotates from the start without any seeding. Rows are only written on the first edit (`storedRoster` stores the default inside the edit's transaction before applying it). The floor is `minDrivers` (1): a count of 0 would otherwise silently revert to the default, so the quick-set clamps to 1 and Remove refuses (and hides itself) at one driver.
  - **Pages** (`BEST:DRIVERS`, a grant for check-in staff; `BEST:ADMIN` covers it by escalation): `GET /drivers` lists enabled teams with a quick-set count form (`POST /drivers/{team_id}/count`, clamped to `minDrivers`–`maxDrivers` (1–10); adds blank-named rows or deletes numbers above N, so surviving names are kept) and the joined display names; `GET|POST /drivers/{team_id}` edits names (`name_<N>`, trimmed, 64 runes) and with `action=add`/`remove` grows the roster or drops the highest number, saving names first. `POST /drivers/{team_id}/deactivate` and `/reactivate` (`number`, `from`) take a driver out of or back into the rotation (see Deactivation below). The team page shows who is next up and at which match. The routes are a sibling `r.Route("/drivers")` **outside** the admin group, whose `RequirePermission(BEST:ADMIN)` would otherwise turn DRIVERS-only users away. The "Drivers" nav child carries `BEST:DRIVERS`.
  - **Temporary XLSX import** (`xlsx_import.go`, one event only until a cloud roster exists): `GET|POST /drivers/import` previews a workbook and writes nothing; `POST /drivers/import/apply` writes the rosters posted back in hidden fields (`team`, `name_<number>`). A stdlib reader (no new dependency) with size caps; one sheet per team, team number in `B7`, `Driver Number, Last Name, First Name` in row 10, drivers from row 11. Names are stored as first name plus last initial; the file is not kept. Numbers that are not exactly 1..N are renumbered by row order with a warning. Bad sheets, unknown, disabled or twice-listed teams are skipped and reported. Each team is one anchored edit effective now (`countEdit` plus names), so re-import is safe; deactivated drivers stay deactivated. Real roster files list students: never commit them. To remove: the file, its test, the template, three routes and the button.
  - **Rotation index** (`game/drivers.go`): a team's competitive placements are numbered 0, 1, 2, ... across every non-Exhibition phase in `phaseSequence` order, match order within a phase. The k-th placement of phase P has index `offset + k`, where `offset` is the team's placement count in the phases before P (`driverOffsets`, one grouped count query). `Module.TeamRotationSlots(ctx, teamID)` lists them with phase name, match and `Started` (anything past Scheduled/Queued), and `RotationNow(slots)` is the first not started, or just past the end.
  - **Rule**: the driver for index j is `modules.DriverAt`. With no anchors it is `j mod N` over the current roster. Otherwise the latest anchor at or before j applies: `Drivers[(Start + j − FromIndex) mod len(Drivers)]`, reading the live roster in the latest epoch (so renames show on matches to come) and the anchor's snapshot in older ones (so past matches keep the driver who drove, under their number at the time). Every placement uses a turn whatever its result (a no-show still counts), so a printed sheet never goes stale because of a result. The candidate phase is never counted (it has no `GamePhase` row).
  - **Exhibition phases** (`RoleExhibition`) run an independent practice rotation that is never carried forward: the assigner gets no offsets and no anchors, so each Exhibition phase starts every team at its first active driver and walks the current active roster (`k mod N`). Anchors are ignored there because they are indexed in competitive placements. Exhibition placements are still left out of `driverOffsets` and `TeamRotationSlots`, so the competitive rotation starts at the same driver whether or not a Showcase was played, and the roster editor's "now" and effective-from choices only ever name competitive matches.
  - **Degrades, never fails**: `driverAssignerFor` is nil (no driver column, no plate line) when no provider is registered (BEST not loaded), there are no teams, or anything errors (logged at `Warn`).
  - **Surfaces**: the grid schedule's `?show=dn` cells (see Grid Cell Composition), the team schedule sheets (Driver column `#3` or `#3 Name`, `&mdash;` for a team without a roster, plus a `Roster: N drivers · starts with #K this phase` line) and the queue plates (`teamPlacementsBefore` gives each queued team's k). The cloud never sees drivers.
  - **Anchors** (`rotation.go`, `DriverAnchor{TeamID, FromIndex, Start, Roster}`, table `best_driver_anchors`, unique on `(TeamID, FromIndex)`, `Roster` a JSON snapshot of the **active** drivers as `{number, name}` with blank names kept blank): every edit that changes which drivers are active — deactivate, reactivate, add, remove last, quick-set count — runs through `editRosterTx` and is anchored at the index it takes effect from. Name-only edits are not. In one transaction it:
    1. stores the default roster if needed (`storedRoster`);
    2. refuses an effective index earlier than the team's latest anchor (`laterChangeError`, named by match through `explainEdit`), since that anchor was computed from the roster as it stood;
    3. works out who is due there (`RotationIndex` over the active drivers);
    4. applies the edit (a `rosterEdit` only mutates rows) and refuses a result with no active driver;
    5. carries the due driver across by **wristband number**, not position (`carryDue`): still active → they keep the turn; taken out → the next active number after theirs, wrapping to the lowest. That is what keeps every other driver's place in the order;
    6. writes a base anchor `{0, 0, old active drivers}` if this is the team's first anchor and the index is past 0, so played matches keep their drivers;
    7. replaces any anchor at the same index (a second change at one match is measured from the first's rotation) with `{index, start, new active drivers}`.

    An edit that leaves the active numbers unchanged writes no anchor. Add, Remove Last and quick-set take effect "now" (`rotationNow`); before the event that is index 0, where an anchor is equivalent to no anchor.
  - **Deactivation**: the team page's Deactivate a Driver form picks an active driver and an "effective from": "Now" (preselected, resolved again at submit so a stale page still means now), any of the team's matches in rotation order (started ones marked), or "After the last scheduled match". `setActiveEdit` flips `Inactive`; nobody is renumbered. A Reactivate a Driver form, shown while any driver is inactive, reverses it the same way, and the driver rejoins in number order. Refused: an unknown number, a driver already in the requested state, an effective-from outside `0..len(slots)`, and leaving no active driver.
  - **Setup tools vs. event changes**: Add issues one above the highest number ever on the roster, inactive rows included. Remove Last deletes the highest-numbered row, and quick-set count deletes or creates rows at the top. Both are setup corrections that free numbers; taking a driver out of an event in progress is a deactivation, which keeps the row.
  - BEST reaches the slots through a local `RotationSource` interface type-asserted from `deps["game"]` (nil-safe: without it "now" is index 0), kept apart from `GameModule` so existing fakes need not grow.
  - **Caveats**: the rotation follows `phaseSequence` (dependency order, ties by phase ID). Rotation indexes are positions, so regenerating an earlier phase after a change moves the matches an anchor points at; reprint with `?team=`. There is no undo for an anchored change other than another change.
- **Aligned ranking tables** (`awards.p2`): every podium and full-ranking table is `table-layout: fixed` with the same `<colgroup>` (Rank `4em`, Division `10em`, Score `7em`, Team takes the rest), so the columns line up down the page however long each table's team names are; a long name wraps inside the Team column instead of widening it. The Eligibility table has different columns and is left on auto layout.

### Contest (`modules/contest/`)

Dual-scope, required module. The cloud side manages contests (named, associated with a region, carrying a roster of teams); the onsite side exposes a "My Contest" screen where the operator picks which cloud contest this onsite server is handling.

| Model | Fields | Purpose |
|-------|--------|---------|
| `Contest` | ID, Name, Frozen, RegionID (→ team.Region) | Contest record (cloud) |
| `ContestRoster` | ID, ContestID (→ Contest), TeamID (→ team.Team), Role (team.ParticipationRole, column `participation_role`) | Roster row; unique on (ContestID, TeamID) (cloud) |
| `OnsiteContest` | ID (the cloud contest ID), Name, Region (plain strings) | Local record of the selected contest (onsite) |

**Frozen-ness**: a frozen contest is finished. `Contest.Frozen` is flipped by `POST /{id}/freeze` and `POST /{id}/unfreeze` (both `CONTEST:ADMIN`-guarded; the path suffix decides the new state, mirroring the game module's score-visibility toggle, and each transition is logged with the acting user's identity). While frozen, the contest record can no longer be edited or deleted and its roster can no longer be changed: `uiViewUpsert` (edit only), `uiViewDelete`, `uiViewRosterInit`, `uiViewRosterAdd` and `uiViewRosterRemove` run through `frozenGuard`, which renders the error page naming `ErrContestFrozen` ("contest is frozen") as the reason. The roster and contest stay readable. Freezing is reversible, so an operator who freezes too early can unfreeze and continue. The cloud's score upload endpoint refuses frozen contests with `409 Conflict` (see Cloud Game Push). The contest list page shows a Frozen/Open tag per contest and hides the Edit/Delete actions behind the disabled styling when frozen; the roster page shows a warning notification and disables its mutation controls.

**Roster** (`/{id}/roster` routes, read page public, mutations `CONTEST:ADMIN`-guarded):
- The roster is independent of the region: `POST /{id}/roster/init` seeds it from the contest's region (enabled teams only; idempotent, existing rows are skipped) and afterwards add/remove edits it directly.
- `GET|POST /{id}/roster/add` adds any team not already on the roster (with an optional `roster_role` select, default Standard); `POST /{id}/roster/{team_id}/delete` removes one.
- **Per-row role**: `ContestRoster.Role` is the cloud's per-contest participation standing (see Participation roles). The roster page renders a per-row role select (`roster_role`) with a Save button for `CONTEST:ADMIN` — both disabled when frozen — and a read-only warning tag for everyone else. `POST /{id}/roster/{team_id}/role` (`uiViewRosterSetRole`, `CONTEST:ADMIN`, behind `frozenGuard`) validates the posted token strictly through `team.ParseParticipationRole` (an unknown token renders the error page naming it and writes nothing) and updates only the matching roster row (a team not on the roster is refused).
- **Filters** (`roster_filter.go`): the roster page (public, so logged-out visitors get them too) carries the team list's filter controls in one GET form: `q` (case-insensitive name substring or number substring), `division_id`, `region_id` and `role`. `role` is the roster row's per-contest `Role`, the one the page shows, not the team row's: `Standard` matches rows with no role and any other token matches exactly. The roster is one contest's teams, so `rosterFilter.apply` filters the single preloaded query in memory rather than in SQL, and the page is not paged. `rosterOptions` builds the selects from the whole (unfiltered) roster: only the divisions and regions its teams belong to, and the roles Standard, the registered roles, then any unregistered role stored on a row. A filtered page shows `N of M teams` with a Clear filters link and its own no-match line; admin controls stay on the rows that remain.
- Deleting a contest cascades to its roster rows.

**Clearing Contest Data** (`module.go`, `POST /{id}/clear`, `CONTEST:ADMIN`-guarded, cloud scope only): erases every row the other modules hold for one contest, which is the only operator recovery path when a site pushed results under the wrong contest ID or re-scheduled after pushing (the push upsert keys on the natural match key, so rows from a stale schedule are never evicted on their own).
- **Discovery**: the module collects `modules.ContestDataClearer` implementations from `deps` at construction (`clearersFrom`, name-sorted so the wipe and its audit log are deterministic); a module that does not implement it is skipped, so a module built with `nil` deps simply clears nothing and reports zero rows.
- **Counts**: the list page calls `ContestDataCounts(ctx)` once per clearer (a grouped query per table, never a query per contest) and merges the results; a clearer's error is `slog.Error`'d and skipped so the list page stays usable. The state travels on each row as an embedded struct (`contestListItem{Contest; Clear}`), because **pongo2 cannot index a `map[uint]T`** (`{{ m.1.X }}` is a parse/exec error and a variable key panics on the type conversion) — attach per-row data via embedding, which promotes the original fields so existing template lookups keep working.
- **Refusals and confirmation**: a frozen contest is refused through `frozenGuard` (see Frozen-ness). The operator must type the contest's name exactly; the check is server-side (case-sensitive, whitespace-trimmed) and the modal's disabled submit button is friction only. A mismatch redirects back with `?clear_error=name` and deletes nothing.
- **Atomicity and audit**: every clearer runs inside one `m.db.Transaction`, so a failure part-way through leaves the contest's data untouched; per-module `slog.Info("Contest data cleared", ...)` lines (contest, name, module, rows, operator) are written only after the commit, so a rollback never claims deletion. Success redirects with `?cleared=<rows>&cleared_for=<id>`; the list page resolves the ID back to a name for the notification (empty when the contest is gone).
- **What is and is not touched**: only the cloud push records (`cloud_match_placements` and, through them, `cloud_scorecard_values`). The contest record, its roster, teams, divisions, regions, the game configuration, and BEST scores all survive. Erasure is not reversible from the UI, but pushes are never blocked by it, so the next correct site push repopulates the cloud Schedules and Scorecards pages.
- **UI**: a `Clear Data` button sits in each row's Actions cell, `is-disabled` + `aria-disabled="true"` when the contest has no stored rows or is frozen (with the reason in `title=`; never `pointer-events:none`, which would swallow the tooltip). Contests with data and not frozen get a per-row Bulma modal (`list.p2`, modeled on `my_contest.p2`) itemizing the labelled counts and total, stating explicitly what the wipe does not touch and that a re-push recovers, and gating its submit on the typed name matching the input's `data-confirm`.

**Cloud endpoints** (public, served by the cloud `Module`):
- `GET /ui/mod/contest/cloud/contests` → `[]cloud.ContestInfo` (cloud ID, name, region, `frozen`; ordered by name). The ID is carried on purpose: an onsite server adopts the cloud contest ID as its own local contest ID.
- `GET /ui/mod/contest/cloud/contests/{id}/roster` → `[]cloud.TeamInfo` (number, name, division, region, optional `role`) for that contest's roster. The `role` key carries the roster row's `ParticipationRole` token and is `omitempty`, so Standard rows are byte-identical on the wire to the pre-role format (old cloud + new onsite and new cloud + old onsite both interoperate); the endpoint never emits the `Standard` display token itself.

**My Contest (onsite)** (`onsite.go`, `CONTEST:ADMIN`-guarded):
- `GET|POST /ui/mod/contest/` lists the cloud contests (fetched up front so cloud failures surface on the page) and persists the selection: the local `OnsiteContest` row's ID is the chosen cloud contest ID; re-selecting replaces the previous row.
- Frozen is cloud state, not local state: the page annotates each contest option with "frozen" and, when the currently selected contest is frozen on the cloud, shows a warning notification (the flag is read from the freshly fetched cloud list into `selectedFrozen`, since `OnsiteContest` stores no flag of its own).
- **Auto-import on selection** (`importContestData`, best-effort, log-and-continue so a transient cloud failure never blocks the selection): (1) if `ListTeams()` shows the local team list is empty, the selected contest's roster is pulled via `Client.GetContestRoster` and upserted through `team.Module.ImportTeams` (the same upsert the cloud/CSV imports use; blank division defaults to `Open`; the wire's `role` rides `TeamRow.Role` onto new teams, and — like `disabled` — is deliberately absent from the re-import update set, so a re-import never overwrites a role an operator set onsite); (2) if no game is loaded (zero `GamePhase` rows), the cloud game file is pulled via `game.Module.ImportGame` (the same `applyGameConfig` as a local upload). The onsite module reaches team/game through local `TeamModule`/`GameModule` interfaces type-asserted from `deps` (nil-safe, mirroring the game module's `TeamModule` pattern), which is why `init.go` declares `Dependencies: ["team", "game"]`.

### Schedule Generation (`pkg/schedgen/`)

| Type | Fields | Purpose |
|------|--------|---------|
| `Config` | Fields, Positions (physical), ActivePositions (0 = all), Teams, Rounds | Scheduler inputs |
| `DivisionConfig` | ID, Fields (pinned, empty = auto), Rounds (0 = global), TeamIndices, NoCompact, PackGroupID (0 = implicit default), PackOrder, PackBreak, PackName | Division-aware scheduling inputs |
| `Schedule` | Config, Rounds, score metrics, RoundsDynamic, Interleaved, ActivePositions, WidthDegraded, WidthReason, PackBlocks | Generated schedule |
| `PackBlock` | GroupID, GroupName, DivisionIDs, FirstMatch, LastMatch, Waves, BreakBefore, UngroupedWaves, Rounds | One packing block's place in the numbering (`Waves` is the block's exact one-based numbers in play order; `FirstMatch`/`LastMatch` are its min/max; `Rounds` is how many consecutive `Schedule.Rounds` entries the block contributes) |
| `Round` | Matches ([]Match), TeamAppearances | Single round |
| `Match` | Placements (map[Location]int), DivisionID | Match with team assignments |
| `Location` | Field (int), Position (int) | Field + position pair |

### Build Info (`pkg/buildinfo/`)

| Variable | Default | Injected via |
|----------|---------|--------------|
| `Version` | `"dev"` | `-ldflags -X ...Version=<ver>` |
| `Commit` | `"UNKNOWN"` | `-ldflags -X ...Commit=<hash>` |
| `BuildDate` | `"UNKNOWN"` | `-ldflags -X ...BuildDate=<date>` |

## Scheduling

### Generators

| Name | Algorithm | Notes |
|------|-----------|-------|
| `Annealed` | Late-acceptance local search + baked archive | High quality; prefers embedded baked artifacts |
| `BID` | Balanced Incomplete Block Design | Pairwise coverage; `RoundsDynamic=true` |
| `RandomSeeding` | Random team assignment | Simple random placement |
| `OneShot` | One-shot generation | Single-pass algorithm |

### Annealed Generator (`anneal.go`, `baked.go`)

The quality-first generator. Registered as `Annealed`, it works in two modes:

1. **Baked (preferred)**: `Generate()` first consults the embedded artifact
   archive (`LookupBaked`). Artifacts live in `pkg/schedgen/baked/` and are
   compiled in via `embed.FS` (`//go:embed all:baked`). A lookup matches on
   (teams, fields, positions) and any artifact with `rounds >= requested`; the
   smallest sufficient round cap wins so truncation discards as little design
   as possible. `Materialize` truncates the design to the requested rounds
   (uniform — each team plays exactly once per round, so the cap stays exact
   and replay gaps can only widen) and applies a fresh random team labeling
   from `Options.Seed` (0 = "no preference": a fresh labeling seed is drawn
   per call, so two events of the same shape never receive identical team
   assignments; a non-zero seed reproduces the labeling exactly). All
   schedule metrics are relabeling-invariant, so one baked design serves
   every event of its shape.
2. **Live search**: with no covering artifact, `AnnealSchedule` runs late-
   acceptance hill climbing (LAHC, history 64) bounded by
   `liveAnnealCeiling` (1M moves) so HTTP requests stay fast.

**Fixed shape = structural round cap.** The search permutes teams into
(round, wave, slot) positions where each round contains every team exactly
once, plus ghost entities (ids ≥ Teams) for the partially-filled last wave
when `teams % (fields×positions) != 0`. Ghost appearances are byes. Every
move class (within-round slot swap, per-round wave rotation, transposition of
two teams over a round subset) is a bijection on this structure, so
`Config.Rounds` is honored with equality in every intermediate state — a cap
violation is impossible, and `Schedule.Validate()` never rejects a search
result.

**Cost** (weighted, all sums so single swaps produce gradients; per-team
shortfalls are squared so the least-served teams dominate and variance
collapses). Two fairness floors outrank matchup quality:

| Term | Weight | Charged on |
|------|--------|------------|
| Back-to-back play (a team's next match inside `minMatchGap` = 2 slots) | ×30000 | once per offending pair of appearances |
| Field imbalance (spread between a team's busiest and quietest field) | ×20000 | `(spread−1)²` |
| Replay shortfall below one round of spacing | ×200 | shortfall² |
| Distinct-opponent shortfall below `min(rounds×(positions−1), teams−1)` | ×1200 | shortfall² |
| Per-(team, location) usage | ×50 | usage² |

Both fairness terms exist because the objective that shipped before them
could not see the defects they prevent: an avoided rematch (1200)
outvied the ~1000 that creating a back-to-back saved, so the search
*bought* back-to-back play whenever it could, and because the location
term counts (field, position) seats, a team spending every match on one
field cost only a few hundred. The ordering is deliberate — pit time
outranks field equity, which outranks opponents.

`gapFloor()` drops the back-to-back floor when a round has fewer than
`minMatchGap+1` waves: with two waves the only way to never land in the
next slot is to stay in one wave for the whole schedule, which is
precisely the one-field camping the field term exists to remove. Those
shapes (two waves a round, e.g. 16 teams / 2 fields / 4 positions) trade
the two off, and an even field split costs each team a few
back-to-backs. A single-wave shape cannot have gaps at all.

Measurements (40 teams / 2 fields / 4 positions / 6 rounds):
`RandomSeeding` achieves closest-replay 2 / 13 distinct opponents; the
annealer achieves 3–4 / 18, which is the theoretical maximum. On the
shape a regional reported (32 teams / 2 fields / 4 positions / 8 rounds)
the pre-fairness artifact had 8 back-to-back occurrences, one team on one
field for all 8 matches, and worst position diversity 4; the same shape
re-annealed with these terms gives 0 back-to-backs, every team exactly 4
matches per field, and worst position diversity 8 (each team on every
seat exactly once) at worst competitor diversity 21.
**Cost is not a cross-shape metric**: it sums per-(team, location) usage²
over `Fields×ActiveWidth()` seats, so a narrower width mechanically scores
worse regardless of quality. Cost ranks permutations *within* a fixed
width only; width choice is structural (see Dynamic Position Degradation).

**Options** (`AnnealOptions`): `Iterations` (0 = scaled, capped for live use;
bake default 5M — measured convergence point up to ~100 teams), `Restarts`,
`History`, `Seed` (0 = fresh seed per call so live requests vary; a fixed
seed ⇒ reproducible results, and bake passes one), `SkipBaked` (bake
sets this so it never re-emits an existing artifact). `BakeOptions()` returns
the bake defaults. Division-aware scheduling is unchanged: each division is
generated (baked or annealed) independently before interleave.

### Dynamic Position Degradation (`degradation.go`)

When the team count divides raggedly into full waves, a wave-sized remainder
of 1 leaves a **solo match** — one team plays nobody (e.g. 9 teams / 1 field /
4 positions over 6 rounds anneals to the `4,4,1` opponent histogram; at 3
positions it is `3,3,3`). Wave-based generators may therefore run on *fewer
than the physical positions per field*. Width is chosen by structural
arithmetic, never by cost, never blocks the operator, and rotates across the
physical positions so location diversity still accrues.

- **Tiers** (`WidthTier`): `TierExact` (teams divide evenly into waves),
  `TierShortWave` (ragged last wave of ≥2 teams), `TierSoloWave` (remainder 1
  — the defect). `TierOf(teams, slots)` is the generic classifier;
  `DivisorTier` (Annealed) and `BIBDTier` (BID: Exact iff
  `(teams-1)%(slots-1)==0`) are the per-generator tier functions.
- **Opt-in interfaces**: `WidthDegradable` (`DegradesWidths() TierFunc`) and
  `WidthCoverage` (`CoversAllPairs() bool`). `GenerateSchedule` probes the
  generator factory for both, calls `ResolveWidth(c, tier, coverage)`, and
  rebuilds the factory with the resolved config. Generators that don't
  implement `WidthDegradable` (RandomSeeding, OneShot, BEST Finals) always
  run at full width, byte-identical to before.
- **`ResolveWidth(c, tier, coverage)`**: bypasses when `c.ActivePositions` is
  pinned non-zero (operator override wins). Candidates are the widths from
  `CandidateWidths(teams, fields, maxPositions)` (widest-first, ≥2 seats
  per match after dividing by fields). Rules: reject any narrower candidate
  whose `OpponentCeiling(rounds, positions, teams) = min(rounds×(positions−1),
  teams−1)` is below the widest candidate's (degradation may never trade away
  matchups; a coverage-declaring generator like BID passes `rounds=teams` to
  neutralize the guard because it adds matches, not rounds), prefer the
  lowest tier, ties go to the widest. Result: `(Config, WidthReport)`;
  a changed width sets `Degraded` + a prose `Reason`.
- **Ceiling guard example** (9 teams / 1 field / 4 positions): rounds=3 →
  4-wide ceiling 8 vs 3-wide 6 → blocked, stays 4; rounds=4 → both 8 →
  degrades to 3.
- **Physical position rotation**: `physicalPosition(activePos, wave, width,
  physical)` = `(activePos+wave)%physical` when `width < physical` (identity
  at full width, so legacy behavior is byte-for-byte). Derived from the wave
  index — never stored — so artifacts and live search cannot disagree and
  results stay seed-deterministic. BID derives the wave from the match index.
- **Schedule surfacing**: `Schedule.ActivePositions` / `WidthDegraded` /
  `WidthReason` carry the decision to callers; `bake schedule` prints
  `Width: <reason>` and the game UI shows an info notification.
- **Score/Validate iterate `match.Placements` directly**, never a
  `field × positions` grid scan: rotation places teams at physical indices up
  to `Positions-1`, so an `ActiveWidth()`-bounded scan would miss them.
- **Division interleave**: `subCfg` propagates `cfg.ActivePositions` (a pin
  wins; 0 lets each division resolve its own width, so a 9-team division can
  degrade while a 12-team division stays full). Because divisions may then
  have different active widths, `interleave` conflict-checks exact
  `(field, position)` seats (`slotSeats`), not just fields. The merged
  schedule reports the narrowest active width and the first degradation
  reason.
- **UI** (`modules/game/schedule.go`): the select-teams page offers a
  "Match Width" `<select name="active_positions">` (only when the full width
  is not `TierExact`), headed by bare "Automatic" = 0, then an explicit
  "All N positions (always full matches)" pin for operators who accept a
  solo-wave match rather than degrade, then the narrower widths; the
  preview page renders `schedule.WidthDegraded` as an info notification.
  Dark positions create no `MatchPlacement` rows (`if tID<0 continue`), so
  no DB change is needed.

### Baked Schedule Artifacts (`baked/`, `baked.go`)

YAML files named `teams<T>-fields<F>-positions<P>-rounds<R>.yml` where `R`
is the round cap. `grid` holds one flow-style row per round; entries are
zero-based team indexes, `-1` = empty slot. Header records the search
metadata (`iterations`, `restarts`, `seed`, `cost`) for reviewability.
Adding a shape = run `bake schedules`, commit the files, rebuild.

**Coverage**: 363 artifacts, all at positions 4 with round caps 6-8 —
1 field for 5-50 teams, 2 fields for 12-50, 3 fields for 75-110. A request
that misses (other position counts, more rounds than every cap, a team
count inside a gap) falls through to live annealing at the 1M-move
ceiling, which stays fast but is measurably weaker than a baked design.
The 3-field range was extended down from 85 to 75 so a large event whose
split comes in short of its expected size is still served by an artifact
rather than by a live search.

**Recorded fairness**: `BakeSchedule` scores the design before writing it,
so every artifact also carries `consecutive_slots` and
`worst_field_spread` — the same two numbers the preview page shows. Neither
is `omitempty`, so an artifact that carries no fairness keys at all is one
baked before the fairness objective existed, and both are
relabeling-invariant, so they describe what any event of that shape
receives. `bake schedules` prints them per shape
(`consecutive-slots=N field-spread=N`). Every artifact was re-baked when
the fairness terms landed (333 then, 363 after the 3-field extension): the
archive, not the objective, is what an event receives, so a shape covered
by a stale artifact would keep the schedule the operator complained
about.

**Active width**: an optional `active_positions` key (omitted = full
`positions`, so all legacy artifacts parse unchanged) records the narrower
match width the design was annealed at. The grid stays in **active-layout**
(`Fields×active_positions` cells); physical rotation is re-derived at
`Materialize` time from the wave index, never stored. `Validate` rejects
`active_positions < 0 || > positions` and checks the grid against
`Fields×activeWidth()`. `LookupBaked` **skips artifacts whose active width
differs from the request's resolved width** (slog.Debug, fall through to live
anneal), so a full-width artifact can never quietly undo a degradation
decision; `Materialize` errors on the mismatch. `BakeSchedule` stores
`active_positions` when narrower and inverts the rotation when reading the
grid back. 16 artifacts (teams 5/6/9 f1, 12 f2, 15 f1 r7-8, 17 f1/f2 r8, all
positions 4) were re-baked at `active_positions: 3` when degradation landed.

**API**: `LookupBaked(Config) (*BakedSchedule, error)` (nil, nil when no
cover), `BakedSchedule.Materialize(Config, seed)`, `BakedSchedule.Validate()`
(grid is a per-round permutation of teams + correct empty slots),
`BakeSchedule(Config, opts)` (always searches, never reads the archive),
`BakedShapes()`, `BakedShapesInDir(dir)`, `ParseBaked(data)`,
`BakedSchedule.Marshal()` (flow rows, parse-compatible with `ParseBaked`),
`BakedFileName(t,f,p,r)`.

**CLI** — `gameday bake schedules` (`internal/cmd/bake_schedules.go`):
batch-bakes a cross product of `--teams/--fields/--positions/--rounds`
ranges, writing artifacts straight into the embed directory (default
`pkg/schedgen/baked`). Range syntax: comma lists and inclusive spans with
optional step — `"8-12,16,24-40:4"`. Flags: `-o/--out` directory,
`--iterations`, `--restarts`, `--seed`, `-w/--workers` (shapes annealed
concurrently), `--force` (re-bake existing), `--dry-run` (print names
only), `--list` (show shapes covered by `--out`). Existing artifacts are
skipped unless `--force`, so a large bake can be interrupted and resumed.
Each bake round-trips through `Materialize` + `Score` before writing, so
artifacts are validated on production and the report shows live-visible
metrics, fairness included (`consecutive-slots=N field-spread=N`). Each
shape is passed through `ResolveWidth(DivisorTier)` first, and the report
line appends `active-positions=N` when the bake is degraded.
Example:

```bash
# One weekend bake for typical club-event sizes.
gameday bake schedules --teams 8-64 --fields 1-3 --positions 2-4 --rounds 3-8 -w 8
```

### Division-Aware Scheduling

`GenerateDivisionSchedule(generator, cfg, divisions)` (`division.go`):
1. Generates an independent schedule per division.
2. Pins divisions to fields (`DivisionConfig.Fields`) or auto-assigns remaining fields evenly (scarce fields are shared across divisions).
3. Interleaves division schedules round-by-round, remapping local field indices to global pinned fields and tagging each match with its `DivisionID`.
4. Greedily compacts matches that use non-overlapping fields unless the division's `NoCompact` is set.

The result is flagged `Interleaved: true`; per-team round-count validation happens pre-interleave per division. The game module's schedule UI (`schedule.go`) builds `DivisionConfig` values from `team.Division` rows (including per-division `NoCompact`) and calls this.

#### Packing Groups

Packing groups decide **which divisions' matches may share a wave, in what order the resulting blocks run through the day, and whether a break separates them**. A mixed-format event (a league of small divisions plus an open bracket on the same day) uses them to hold one set of divisions in one contiguous block instead of letting the interleaver pack everything freely. The plan is authored next to the divisions it talks about (`Team > Packing`) and read by the game module when it builds the division configs.

- **The rule**: divisions sharing a `PackGroupID` are packed as one block, and blocks are emitted sequentially in `(PackOrder, PackGroupID)` order, so **matches never merge across a block boundary**. Inside a block the usual first-fit compaction still applies and `NoCompact` still vetoes it. Field pins remain the authority on *which fields* a division may use; packing only decides *when*.
- **Schema** (`modules/team/packing.go`): `PackGroup` (unique `Name`, `Order`, `BreakBefore`) plus `PackGroupMember` (unique `DivisionID`, optional `FieldID *uint`), migrated from the team module's `Migrate()` with the group first for the Postgres foreign key. The unique index on `DivisionID` makes one-group-per-division a schema guarantee. A division in no group is absent from `DivisionPacking()`, which is how callers tell "grouped" from "pack as before". Deleting a division deletes its membership first, in one transaction (Postgres enforces the member's foreign key to its division).
- **UI** (onsite only: the cloud mounts no packing routes and no nav child; `GET /packing` unguarded, `add`/`{id}/edit`/`{id}/delete` `TEAM:ADMIN`, with a "Packing" nav child): the list page shows the groups in play order — `(Order, ID)`, exactly the order schedgen emits blocks in — with each member division and its narrowed field, then names the divisions in no group, because "which did I forget" is the check an operator makes before generating. The form re-shows the submitted values on any refusal and validates: a name is required and unique, `Order` clamps to ≥ 0 (a negative order would sort a group ahead of the ungrouped divisions, which always play first), `BreakBefore` clamps to `maxPackBreak` (20), a division already held by another group is refused by name, and narrowing may only name a field the division is already pinned to. `pinnedFieldsByDivision` reads the game module's `field_divisions` join through the raw-SQL, no-import pattern (as `game` does for `contests`), because team cannot import game.
- **schedgen** (`division.go`): `interleave` partitions the per-division results with `partitionPackingBlocks` **before** any round is built, runs the untouched `interleaveRounds` once per block, and concatenates, so a block boundary cannot be compacted away. `Schedule.PackBlocks` reports each block's `FirstMatch`/`LastMatch` (one-based, break gaps included) and the `UngroupedWaves` the same divisions cost packed flat. The implicit group's order and break are forced to zero and it sorts first, so ungrouped divisions play ahead of the authored blocks; a block with no waves is skipped entirely, so an empty member contributes neither waves nor a break.
- **Additive by construction**: with no division grouped, no `PackBlocks` are reported and the merge is the pre-packing one, which `pkg/schedgen/packing_test.go`'s golden test pins against a verbatim copy of the old loop. An event that never opens the Packing screen generates byte-identical schedules.
- **Pack layout** (`Config.PackLayout`, `numberBlockWaves`): a packed schedule can run its blocks **end to end** (`PackLayoutBlocks`, the zero value, the historic behavior) or **woven** (`PackLayoutWeave`), which deals the blocks' waves round-robin so packs alternate wave by wave (U O U O) instead of one group owning the morning. The choice is per generation, never stored: the select-teams form's `pack_layout` select feeds `generateDivisionSchedule`, which copies it onto the merged `Schedule.Config`. Weave never mixes a pack within a wave and never pads: when a short pack runs out its waves stop and the long pack continues back-to-back (U O U O U U). `BreakBefore` is inert under weave (every block reports `BreakBefore: 0` and the numbering stays dense); the UI says so rather than silently ignoring the declared break. The numbering contract is layout-independent: the merged `Schedule.Rounds` walk stays block-major (blocks in `PackBlocks` order, a block's waves in play order), each block's `Waves` carries its exact numbers, and a consumer's numbering is the concatenation of the `Waves` lists, so weave changes only *which numbers* waves get, never the `Rounds` structure. Because the `Rounds` walk is block-major, nothing that displays or stores a schedule may walk it directly: a woven preview that did showed pack A's rows 1,3,5,7 then B's 2,4,6,8 under a "round 2", which read as blocks with a break (see `scheduleWaves` below).
- **game threading** (`modules/game/packing.go`): `divisionPacking` reads the plan through the `TeamModule` interface, and any failure (including a database that predates the packing tables) degrades to "no groups" rather than failing generation. `buildDivisionConfigs` is the pure half — pins become the generator's 0-based field indices, group identity threads onto every member, a member's fields narrow to the plan's `FieldID`, configs sort `(PackOrder, PackGroupID, ID)` — and returns warnings with the configs. `generateDivisionSchedule` is a thin wrapper returning `(schedule, warnings, error)`.
- **One numbering** (`schedgen.Schedule.MatchNumbers`, wrapped by the game module's `flatMatchNumbers`, and `scheduleWaves`): every wave's match number comes from one list, dense from 1 with no blocks and otherwise each block's `Waves` in play order (falling back to the `[FirstMatch..LastMatch]` range for blocks built without one), with unclaimed trailing waves continuing dense. Under weave the per-block lists interleave by number (`1, 3` then `2, 4`), which is exactly why `Waves` and not the min..max range drives the walk: a woven block's range spans other blocks' numbers and would double-count the cost line and misnumber the placements. The preview write loop, the accept flow (which only re-points `PhaseID`, so gaps ride along untouched), the schedule page and the preview grid all read that one list, so no two surfaces can disagree about a match number. `scheduleWaves` (`packing.go`) is the one walk the preview writes placements from and renders its grid from: each wave with its number from that list, sorted into play order, and its round counted from the start of its own block via `PackBlock.Rounds` (an unpacked schedule, or blocks without a recorded count, keep the walk index). The stored `MatchPlacement.Round` is therefore per block — a second pack's first round is round 0, not 1 — which is what the schedule page, queue plate and cloud push carry.
- **Warnings, not lint**: a pack group is onsite database state, so `LintConfig` never sees it. `groupFieldCollisionWarnings` names two members of one group whose pins meet on a field, since they cannot play at the same time and so run one after the other inside their own block (divisions with no pins are auto-assigned and skipped); `bracketizationWarnings` tells the operator, for a `Semifinal`, `Final` or `Wildcard` phase, which division will play on more than one field, since that gives away the point of bracketizing (`Wildcard` is compared by string because BEST registers the role and game cannot import BEST). It reads the packing plan the same way `buildDivisionConfigs` applies it, so a division narrowed to one of its pinned fields is not warned about, while one whose narrowed field is stale still is; a narrowed field that has gone stale is reported and ignored, keeping the pins. On a division-aware phase, a selected team with no division has no per-division schedule to join, so the preview handler drops it before generation (`splitTeamsWithoutDivision`) and `noDivisionWarning` names it by number and name; before this it was dropped silently when it sorted last and otherwise shifted the team indices so `Validate()` failed with "team 0 does not appear in schedule". When no selected team has a division, nothing is dropped and generation falls back to one flat schedule. The preview's Accept form carries only `override`: Accept re-points the candidate's `PhaseID` and never re-generates, so the pack layout is not resubmitted. Every warning is `slog.Warn`'d and rendered as its own notification on the preview.
- **Preview block summary**: `packBlockSummary` gives one row per block (group, divisions, the fields its own waves actually used, the block's `MatchNumbers` label, break before, waves), with the group name falling back to `Default`; `matchNumberLabel` renders a contiguous run as a range (`1&ndash;2`, template `|safe`) and a woven block's scattered numbers as a comma list (`1, 3, 5, 7`), and `blockWaveCount` counts from `Waves` so the summary's walk cursor stays right under both layouts. `packCostLine` states the price in waves (`Grouped into N waves; packing every division together would take M…`), staying silent when grouping cost nothing. Both are gated on `packBlocks` in `schedule_preview.p2`, which also names the layout in effect (weave's alternation plus the reserved-breaks note, blocks' end-to-end line). The pack-layout select on select-teams is gated on packing groups existing and the phase being division aware, so an unpacked event is never lectured.
- **Reserved numbers are simply skipped**: a block's `BreakBefore` leaves its match numbers unplayed, and every surface (preview grid, schedule page, CSV, plates, cloud push) just shows the numbering jump from the last match before the break to the first after it. There is no band row: the earlier `insertBreakBands` band was removed because it was inserted before the active phase's completed-match filter and floated alone at the top of the list once the matches around it were played.
- **Scope**: onsite only: the team module registers the packing routes and the "Packing" nav child only when its scope is not cloud (the tables still migrate, since deleting a division clears its membership). The cloud receives the resulting match numbers, not the plan that produced them.

### CLI Usage

```bash
gameday bake schedule <generator> <rounds> <fields> <positions> <teams>
```

Output rendered via `github.com/jedib0t/go-pretty/v6/table`, followed by
the schedule's high-level metrics and a `Fairness:` line reporting
`consecutive-slots` and `worst-field-spread`.

### Scoring Metrics (`score.go`)

`Schedule.Score()` evaluates:
- **ClosestReplay** — minimum match gap between any team's appearances.
  `Score()` measures every gap on `MatchNumbers()` (play order), never on
  a round's index arithmetic: packed and compacted schedules have rounds of
  different widths, a weave alternates packs, and a break reserves numbers,
  all of which the old `index + roundID*width` slot got wrong (it could
  report a negative replay)
- **WorstLocationDiversity** — distinct (field, position) pairs per team
- **WorstCompetitorDiversity** — distinct opponent teams per team
- **ConsecutiveSlots** — how often a team's next match is the very next
  slot, which leaves it no time to pit (the number teams notice first).
  Stays 0 for a shape that runs one wave per round: there every team is
  in the next slot by construction, so the count would describe the shape
  rather than a choice the scheduler made.
- **WorstFieldSpread** — the widest gap, over all teams, between a team's
  busiest and quietest field, measured across the fields the team's
  division may play on (`Schedule.TeamFields`, set by the division
  interleaver; flat or hand-built schedules use every field the schedule
  uses). A division pinned to one field cannot spread its matches, so it
  scores 0 instead of its full match count. 0 or 1 means everyone plays an even share on each field; a value
  near the round count means a team barely ever leaves one field. Always 0
  for a one-field event.
- **TeamAvgScore** — aggregated team quality score

Both fairness numbers are on the schedule preview page (Fairness table,
beside Diversity) and in the artifact headers, because "Closest Replay: 1"
was visible on the preview page but gave the operator nothing to act on.

`Schedule.Validate()` ensures every team plays the expected number of rounds.

## Event Bus (`pkg/event/`)

`pkg/event` implements a framework-agnostic publish/subscribe event bus used for real-time updates. It has no web/HTTP dependency in the core (only stdlib + `github.com/coder/websocket` for the websocket export).

**Core types** (`event.go`):
- `Event{Type string, Data any}` — what producers publish. Types are dot-separated strings, e.g. `game.match.state` (convention: `<module>.<noun>.<fact>`). Reserved system types: `subscribed`, `close`.
- `Envelope{Seq uint64, TS time.Time, Type string, Data json.RawMessage, Replay bool}` — what consumers receive and the JSON wire format. `Seq` is a monotonically increasing per-bus sequence number; consumers can detect gaps (dropped events) from it.

**Producer API** (`bus.go`):
```go
if ws.Bus() != nil {
    ws.Bus().Publish(ctx, event.Event{Type: "game.match.state", Data: payload})
}
```
`Publish` marshals `Data` to JSON eagerly (fail fast) and never blocks on slow consumers. Returns `event.ErrClosed` if the bus is shut down, `event.ErrBadType` for empty/reserved types.

**Consumer API (Go)**:
```go
ch, _ := ws.Bus().Subscribe([]string{"game.match.state"}) // nil = all types
```
Each subscriber gets a buffered channel (default 256). If a subscriber's buffer is full, events are dropped for that subscriber only (logged via slog); producers and the dispatcher are never blocked.

**Websocket export** (`handler.go`): mounted at `/ui/events` (open by default, like the public scoreboard data endpoint; wrap in `RequirePermission` to restrict). Query params:
- `types` — comma-separated filter (empty = all)
- `replay` — number of recent envelopes to replay on connect (each flagged `replay: true`); backed by an all-types ring buffer (default 256, `event.WithReplaySize(0)` disables)

Every connection receives a `subscribed` envelope first (`{"types":[...],"seq":N}`), then replay (if requested), then live events. On bus shutdown a `close` envelope is sent and the connection closes cleanly.

**Server wiring**: `web.EventBus(bus)` option attaches the bus; `Server.Bus()` returns it (nil if not configured — modules must nil-check). `onsite_serve.go` creates the bus, passes the option, handles `/ui/events` via `bus.Handler()`, and calls `bus.Close()` on shutdown. Modules reach the bus through the `*web.Server` they already hold; no module needs to import `pkg/event` unless it consumes events.

**Browser client** (`pkg/web/ui/static/js/eventbus.js`, served at `/static/js/eventbus.js`):
```js
const bus = createEventBus({ url: '/ui/events', types: ['game.match.state'], replay: 100, onEvent, onStatus });
bus.close();
```
Vanilla WebSocket; pings every 15s, gap-detects via `seq`, reconnects with exponential backoff + jitter.

## Sound Effects (`pkg/sfx/`)

`pkg/sfx` plays the short sounds an event runs on through the machine's audio output, using `github.com/gopxl/beep/v2` (WAV decoding + `speaker` playback; the audio device itself is opened by `oto`, which needs no CGO).

- **Player**: `sfx.New(opts ...Option) *Player`. `Play(name)` starts a sound and returns once playback is queued; `PlayAndWait(name)` blocks until it finishes, which is what a play-and-exit command needs so the sound is not truncated by process exit; `Duration(name)` reports how long a sound runs; `Stop()` silences; `Close()` releases the device (player unusable afterwards, `ErrClosed`); `Sounds()` lists the available names (sorted, extension stripped). Safe for concurrent use.
- **One sound at a time**: `Play` cuts off whatever was already playing (the speaker is cleared first), because an announcement should interrupt the previous sound rather than queue behind it. `Stop` does not unblock a `PlayAndWait` (beep's `speaker` has no cancellable wait), so the two are not combined.
- **Names**: base names without extension — the constants `StartOfMatch`, `MatchAlmostOver`, `MatchFault`, `EndOfMatch`. A name may be given with its `.wav` extension too; an unknown name is `ErrNotFound`, resolved *before* the audio device is opened.
- **Embedded library**: `//go:embed all:sounds` in `embed.go`, rooted via `fs.Sub` at the files themselves so callers address `start-of-match.wav`, not `sounds/...`.
- **Source replacement**: `GAMEDAY_SFX` (read once by `New`) points the player at a directory on disk instead; anything that is not a readable directory is warned about and falls back to the embedded library. `WithDir(dir)` does the same explicitly, and `WithFS(fsys)` supplies any `fs.FS` (used by tests). Precedence: `WithFS`/`WithDir` > `GAMEDAY_SFX` > embedded.
- **Decoding**: sounds are decoded on first `Play` and their samples cached (`beep.Buffer`), so repeats are cheap and decode errors surface on the call that hit them (a corrected file becomes playable). Sounds are resampled to 48 kHz at quality 6, since the library mixes 11 kHz whistles with a 44.1 kHz voice recording.
- **Failure policy** (`speakerSink`, process-wide — the audio library allows one device per process): a device that reports it is unusable (headless server, no sound card) is logged once and remembered, so a machine without speakers never becomes an event-day problem. A device that merely fails to answer within `openTimeout` (5 s) yields `errOpenTimeout` for that call and is retried for the next sound; the attempt is never retried in parallel.
- **Not wired into the server**: no module or serve path constructs a `Player`; sound playback lives in the `onsite sfx` and `onsite tray` commands, which run on the machine connected to the speakers (see Announcer below).

## Announcer (`pkg/announcer/`)

`pkg/announcer` turns the match clock's events into sounds. It subscribes to the clock and plays the matching sound, so the arena hears the clock while operators run it from the timekeeping page.

- **Mapping** (the wire contract, spelled out rather than imported from `modules/game` because an announcer runs against a server it does not share a build with; `SoundFor` and `EventTypes` expose it): `game.clock.start` → `start-of-match`, `game.clock.hurry` → `match-almost-over`, `game.clock.end` → `end-of-match`, `game.clock.cancel` → `match-fault` (teams who hear a cancelled run must stop either way, and silence would leave them waiting for a start that is not coming). Only the envelope's `Type` is read; the clock's payload is ignored.
- **Two modes**: in-process (`WithBus`, announces a bus the same program created) and remote (the default — dials `<server>/ui/events?types=...`, the websocket `onsite serve` already mounts) so the box with speakers need not run the server.
- **Server address**: `WithServer(base)` or `GAMEDAY_SERVER` (e.g. `http://192.168.1.10:8080`); otherwise `DefaultServer()` builds `http://localhost:<port>` from `GAMEDAY_PORT` (default `8080`). A base URL may carry its own path and query, which are preserved with `types` appended. `Validate()` reports a malformed address to the caller that supplied it, rather than to a background retry loop; both commands validate up front.
- **Reconnect**: remote mode retries with capped exponential backoff plus jitter (500 ms → 15 s, 250 ms jitter, mirroring `eventbus.js`), resetting the attempt counter after the server's `subscribed` envelope, so an announcer started before the server still works. `Run(ctx)` blocks until the context ends, returning its error (`onsite sfx` treats `context.Canceled` as an ordinary exit).
- **Replayed events are skipped**: an envelope flagged `Replay` makes no sound, so a reconnecting announcer cannot announce a match that ended minutes ago.
- **A failing sound never ends the run**: playback errors are logged and the subscription continues, so a machine whose audio drops mid-event stays useful.
- **`onsite sfx [sound]`** (`internal/cmd/onsite_sfx.go`): with one argument, plays just that sound via `PlayAndWait` and exits; with none, announces the clock until `SIGINT`/`SIGTERM`. `--list` prints the playable names. Names are matched leniently (`normalizeSoundName` trims space and `.wav`, lowercases, and splits camelCase/underscores, so `StartOfMatch`, `start_of_match` and ` START-OF-MATCH.wav ` all resolve); an unknown name exits 2 with the available list in the log.
- **`onsite tray`** (`internal/cmd/onsite_tray.go`): a `clockPlayer` switch owns the announcement (on at startup, matching the checkbox), toggled by a `Play clock sounds` checkbox and turned off when the applet exits. Checkbox state is gameday's, not `systray`'s — the library never flips a checkbox itself, so the callback writes back `SetChecked(clock.toggle())`. Playback happens on goroutines because menu callbacks run on the platform event loop. Every sound in the library gets a top-level `Play <Sound>` entry (`titleCase` for the name: `start-of-match` → `Start Of Match`) that plays it immediately, so levels and output selection can be checked without starting a match. **Test entries must not be a submenu**: whether a submenu ever receives its children is the tray host's choice, and hosts that expand lazily ask `AboutToShow` before fetching — `systray` v0.3.0 answers `false` unconditionally (`internal/platform_linux.go`), so the children are never fetched and the submenu opens empty. An unusable `GAMEDAY_SERVER` makes the tray indicator-only: the checkbox is omitted and the reason logged, rather than hidden in a retry loop.
- **Testability**: `Announcer.player` is an unexported one-method interface (tests assign it directly, since `WithPlayer` takes the concrete `*sfx.Player`); `Announcer.dial` stands in for the websocket; `startClockPlayer(ctx, listen)` is the tray's seam. Remote tests run against `httptest.NewServer(bus.Handler())`, and because a subscription sees only post-subscribe events they republish until a sound arrives (`publishUntilPlayed`).

## Cloud Client (`pkg/cloud/`)

`pkg/cloud` is the HTTP client for talking to the cloud instance. It is stdlib-only (no new `go.mod` dependencies) and is the single place onsite→cloud communication happens; modules never issue outbound HTTP directly.

- **Base URL**: `New(opts ...Option)` reads `GAMEDAY_CLOUD` (fallback `DefaultBaseURL = "https://gameday.gizmoplatform.org"`) and trims trailing slashes. `WithBaseURL` overrides the env var; `WithTimeout` overrides the 10 s default. `Client.BaseURL()` exposes the resolved base.
- **Auth seam**: `Authenticator` is a single-method interface (`Apply(ctx, *http.Request) error`) installed via `WithAuthenticator`, or the `WithBasicAuth` / `WithBearerToken` shortcuts which wrap the ready `BasicAuth{Username, Password}` (sets `Authorization: Basic ...`) and `BearerAuth{Token}` (sets `Authorization: Bearer ...`) types. When no authenticator option is given, `New` falls back to `GAMEDAY_CLOUD_TOKEN`: if set, every request carries `Authorization: Bearer <token>`; an explicit option always wins over the env var.
- **Wire**: `Do(ctx, method, path, query, out)` builds `base + path + query`, sets `Accept: application/json`, applies the authenticator when set, and decodes the JSON body into `out` (`nil` → discarded). `DoBytes(ctx, method, path, query)` returns the full raw body untouched, for non-JSON payload types (the game setup YAML). `DoJSON(ctx, method, path, query, body, out)` is the body-capable variant: it marshals `body` to JSON, sets `Content-Type: application/json` (only when `body` is non-nil), and decodes the response into `out`. Non-2xx responses return `*cloud.Error` (status + trimmed first 512 bytes of body).
- **Request compression**: a `DoJSON` request body is gzip-compressed and carries `Content-Encoding: gzip` (measured 15× on a synthetic 800-placement four-phase payload: 217 KB → 14 KB, and this traffic crosses the slowest links an event runs on). `gzipBytes` does the compression in `doWithBody`, so the decision is in one place and applies to every future JSON push. `WithRequestCompression(false)` turns it off; it is only needed against a peer that mangles `Content-Encoding`, because Gameday cloud endpoints accept compressed and uncompressed bodies alike. A nil body still sends no body and no `Content-Type`. Responses need no work: `net/http` advertises and transparently decodes `Accept-Encoding: gzip`.
- **Per-feature convention**: each cloud feature owns a sibling file in the package with its wire types and methods (e.g. `teams.go` with `RegionInfo`/`TeamInfo` + `GetRegions`/`GetRegionTeams`; `games.go` with `GetGameFile`; `scores.go` with `ContestPlacement` + `PushContestData`). The game feature deliberately has no client-side wire types for the setup file: the raw YAML setup file is the single source of truth and is applied by the same parser/upsert as a local file upload. Add the next feature as a new file, not by growing `client.go`.

### Team Cloud Endpoints (served by a cloud instance)

The `team` module exposes two public read-only JSON endpoints, keyed to the `pkg/cloud` wire shapes:

- `GET /ui/mod/team/cloud/regions` → `[]RegionInfo` (name + team count; includes disabled teams and zero-team regions; ordered by name).
- `GET /ui/mod/team/cloud/teams?region=X` → `[]TeamInfo` (number, name, division, region; unknown region → 404 `{"error":"region not found"}`; omit `region` for every team; ordered by number).

### Cloud Team Import (onsite)

`GET/POST /ui/mod/team/import-cloud` (both `TEAM:ADMIN`-guarded; a "Cloud Import" child sits in the Team nav next to "Bulk Import") lists the cloud regions with per-region counts, and a per-region POST pulls the roster via `Client.GetRegionTeams` and applies it through `upsertTeamRows` — the same upsert the CSV bulk import uses. The upserts on team number, get-or-creates the divisions/regions the rows reference, defaults a blank division to `Open`, and never writes `disabled` (a re-import cannot resurrect a manually-disabled team). Success → 303 to `?imported=N`; a cloud failure renders the import page with an error notification and writes nothing.

Note: `GAMEDAY_CLOUD` is the **base URL of the cloud instance the client dials**; `GAMEDAY_CLOUD_DB` is the **local SQLite file path** `cloud serve` stores its database at. They are distinct — do not conflate.

Also note route registration is scope-exclusive (see Scope-conditional routes above): the factory receives the entrypoint scope and the cloud-scoped module registers the shared management screens plus the cloud pull endpoints, so the cloud JSON endpoints do not exist on onsite instances and the import UI does not exist on cloud instances. The same applies to the game module's cloud endpoints and import UI.

### Game Cloud Screens (served by a cloud instance)

The cloud-scoped `game` module also serves the shared management screens: `GET /ui/mod/game/active-configuration` (Configuration, `GAME:ADMIN`-guarded) displays the active game config, and `GET/POST /ui/mod/game/setup` (Setup, `GAME:ADMIN`-guarded) uploads a game setup file through the same `applyGameConfig` as the onsite local upload. The cloud instance is where the game design is authored and maintained before it is pulled to the sites.

### Game Cloud Endpoints (served by a cloud instance)

The `game` module exposes two cloud endpoints. `GET /ui/mod/game/cloud/setup` returns the configured game as a `text/yaml` document in the same shape the local setup upload accepts (`Field.Positions`, `Game.Phases` with `AdvancementFilters`, `Game.Elements` with `States`/`Values`, and an optional `Clock` section). It is public on purpose: the game file is game design, not sensitive data, and is pulled by other Gameday systems. Runtime state is stripped so a re-import carries the design, not live operations: phase `Active`/`Frozen`/`HideScores` are zeroed, and the clock's runtime `NextMatch`/`NextMatchPhase` pointer is never exported (the clock section is omitted entirely when no clock is configured). `POST /ui/mod/game/cloud/contests/{id}/scores` stores a site's schedule and scorecard data for one contest (see Cloud Game Push below); it is guarded by `GAME:SYNCHRONIZE` (satisfied by `GAME:ADMIN` via module-admin escalation) since it writes to the cloud's stored data. It refuses a frozen contest with `409 Conflict` and a JSON `"contest <id> is frozen and no longer accepts uploads"` body (see Frozen contest uploads below).

### Cloud Game Import (onsite)

`GET/POST /ui/mod/game/import-cloud` (both `GAME:ADMIN`-guarded; a "Cloud Import" child sits in the Game nav under "Setup") fetches the YAML via `Client.GetGameFile` (the GET pre-fetches so cloud failures surface on the page) and applies it through `applyGameConfig` — the same upsert the local setup file upload uses (positions, phases + advancement filters, elements + states, and the clock when the file carries a `Clock` section). `ScorecardElement` rows are not in the file and are regenerated via `exprForElementState`. Success → 303 to `?imported=1`; a cloud or parse/apply failure renders the import page (or `errors/internal.p2` for parse/apply) with an error and writes nothing.

Note: `applyGameConfig` inserts each phase **before** its advancement filters. Postgres enforces the `game_phase_id` foreign key on `game_phase_advancement_filters`, so inserting a filter before its phase fails (SQLite does not enforce FKs, which is why the original ordering bug only surfaced on Postgres). Filter IDs are assigned sequentially across phases in YAML order, so re-imports stay idempotent.

Note: `Active`/`Frozen`/`HideScores` are runtime operations state owned by the schedule page, not design state. Because the cloud export zeroes them (and any re-upload would otherwise clobber them), `applyGameConfig` re-reads each phase whose ID already exists in the database and inherits its stored flags; design fields from the file are still applied. A phase that is new to the database keeps the file's flags, so a game file can still introduce an active phase.

### Cloud Game Push (onsite)

`GET/POST /ui/mod/game/push-cloud` (both `GAME:ADMIN`-guarded; a "Cloud Push" child sits in the Game nav) pushes the selected contest's schedule and scorecard data to the cloud instance. The push is a single `POST /ui/mod/game/cloud/contests/{id}/scores` (via `Client.PushContestData`) with a bare `[]cloud.ContestPlacement` array in the body, gzip-compressed with `Content-Encoding: gzip` (see Request compression under Cloud Client above); the contest ID in the URL is authoritative. The cloud endpoint is guarded by `GAME:SYNCHRONIZE` (see Game Cloud Endpoints above), so the cloud instance must have a profile with that grant (or `GAME:ADMIN`) to accept pushes. The cloud endpoint stores the data via delete-then-create in a transaction keyed by the URL contest ID, so a re-push replaces the stored data in place. The onsite push guards on `selectedContestID != 0` (no contest selected → error, nothing sent). Success → 303 to `?pushed=1`; a cloud failure renders the push page with an error notification and is logged via `slog.Error` (with the contest ID). The cloud endpoint writes a JSON `{"error": ...}` body on each failure path (bad contest ID, decode error, transaction error, each also logged via `slog.Error`), so the message round-trips through `cloud.Error.Message` to the onsite push page. The cloud side is store-only this phase (no read-back endpoint).

**Upload body coding** (`pkg/web/body.go:RequestBody`, used by `cloudContestScoresData`): the handler reads its body through `web.RequestBody(r)` rather than `r.Body`, which transparently gunzips a `Content-Encoding: gzip` request and passes an absent or `identity` encoding straight through, so an older onsite server (or a hand-built `curl`) still uploads fine. The encoding is matched case- and space-insensitively. A coding the cloud cannot read, and gzip bytes whose stream header is unreadable (plain bytes claiming to be gzip), are refused with `415 Unsupported Media Type` and a JSON error body; a gzip stream whose header is valid but whose payload is corrupt or truncated surfaces later, at JSON decoding, as `400`. Either way nothing is stored, since the refusal happens before the transaction. The returned reader is closed by the handler, which releases the gzip reader back to the pool and closes the underlying body. `RequestBody` lives in `pkg/web` because it is transport plumbing any module's endpoint can use, while `pkg/cloud` stays client-only.

**Frozen contest uploads** (`contestFrozen`, `push.go`): the upload endpoint asks the contest module's table whether the contest is frozen before storing anything, through the shared minimal local struct `contestRow` (`TableName() = "contests"`, carrying `ID`, `Name`, `Frozen` — the same no-import table-read pattern as `onsiteContestRow`, used for both names and the frozen flag). A frozen contest is refused with `409 Conflict` and a JSON error body, which the onsite push page and the background push already surface through `cloud.Error.Message`. The check is deliberately permissive in its failure modes: a contest with no row, or a cloud whose `contests` table does not exist yet, counts as not frozen, so the refusal only ever blocks an explicit operator freeze and never silently drops pushes.

**Frozen phase scorecards** (`phaseEditGuard`, `ErrPhaseFrozen`, `scorecard.go`): a frozen phase is final, and its scorecards accept no edits whatsoever, referee included. `uiViewScorecardSubmit` runs the guard between loading the placement and opening the submit transaction: for a frozen phase it `slog.Warn`s the refused attempt (phase, name, acting identity), answers **409 Conflict** with `errors/internal.p2` naming the phase, and returns before anything is written or pushed. `uiViewScorecard` reads the flag off the `Phase` it already preloads and folds it into `edit_disable`, so the page renders read-only with a warning notification driven by the new `phase_frozen` template variable (keyed on its own variable so the cloud detail page and the calculator, which set `edit_disable` / `IsCalculator`, render unchanged). `DebugGenerateScores` (`debug.go`) is deliberately **not** gated: `gameday debug game genscores` stays the command-line escape hatch for a score that has to be rewritten after a freeze.

**Scorecard submit errors** (`uiViewScorecardSubmit`, `scorecard.go`): every failure inside the submit transaction (non-numeric form value, store errors, an expression that fails or yields a non-integer score) is returned as a wrapped error. The transaction rolls back, so the previous score and values survive. The handler then renders `errors/internal.p2` with the error and does **not** redirect, and no cloud push is scheduled. Only a committed submit redirects back to the scorecard list.

**Onsite scorecard list** (`uiViewScorecardList`, `scorecard.go`, `views/game/scorecard_list.p2`): columns are Phase, Match, Field, Position, Team, State, Score, and a View button, matching the cloud lookup page's columns. The finalized score comes from `MatchScore`, which points at its placement (`MatchScore.MatchPlacementID`) rather than the other way round, so it cannot be `Preload`ed: the handler collects the page's placement IDs, loads those scores in one `match_placement_id IN ?` query, and hands the template `[]scorecardListRow{Placement, Score, Scored}`. **The dash is keyed on match state, not on score-row presence**: `Scored` is `MatchState.Scored()`, true exactly for the terminal states `Complete`, `NoShow` and `Disqualified` (the same terminal set `buildScheduleRows` uses for `Completed`). A submit writes its `MatchScore` and flips the placement to `Complete` in one transaction, so a terminal state always carries a definitive score, while `Scheduled`/`Queued`/`Running`/`Scorable` are still in flight and render `&mdash;`. The cloud lookup page (`cloud_scorecards.go`, `views/game/cloud_scorecards.p2`) applies the identical rule to `CloudMatchPlacement.State`, which is why no wire change was needed: a pushed `Score` of `0` cannot distinguish unscored from a real zero, but `state` is already carried in the push and refreshed on re-push (`push.go` `DoUpdates`), so both pages agree with no version skew between onsite and cloud builds.

**Position row banding** (`bandScorecardRows`, `scorecard.go`): a `FieldPosition` carries two colors (`Color1` light, `Color2` dark) so that two rows **of the same position** stacked one above another can still be told apart. The scorecard list therefore paints the Position cell with `scorecardListRow.BandColor`, which is `Color1` by default and `Color2` only for a row whose immediately preceding row has the same `PositionID` and is itself still on `Color1` (so three or more stacked rows of one position alternate). Alternating on row index instead shades every other row of a single-position listing, which reads as two interleaved positions. Because the list is `Order("phase_id, match, field_id, position_id")`, adjacent rows normally differ in position and the whole table sits on the primary colors; the alternate color only appears once the operator filters down to one position (or hides the other position's rows). The band color must be computed in Go for this reason, since pongo2 cannot see the previous iteration. The template keeps the `color: black;` convention position-colored cells use for dark-mode readability.

**Automatic push on scorecard submit** (`scheduleCloudPush`, `push.go`): after a scorecard submit's transaction succeeds, `uiViewScorecardSubmit` requests a best-effort push of the same data. The push runs in a background goroutine, so the referee's redirect never waits on the cloud.
- A server with no contest selected is skipped (debug log).
- Failures are logged at `Warn` and never surface to the referee; the manual Cloud Push page remains the way to retry.
- Each push is bounded by `autoPushTimeout` (30 s).
- Pushes are serialized and coalesced through `Module.autoPush` (`autoPushState`): at most one runs at a time, and any submits that arrive meanwhile collapse into exactly one follow-up push that re-exports the latest state. Serializing matters because each push replaces the contest's full data on the cloud, so an older export must never land after a newer one.
- Test modules built by `newTestModuleWithDB` default `GAMEDAY_CLOUD` to an unreachable local port (so tests never dial the real cloud) and wait on `autoPush.wg` during cleanup.

The wire types live in `pkg/cloud/scores.go` (`ContestPlacement` with `FieldName` (`field_name,omitempty`) carrying the site's field name, since fields are created per site and the cloud cannot name them from the ID; it is stored on `CloudMatchPlacement.FieldName` and refreshed on re-push via the upsert's `DoUpdates`; `PhaseName` (`phase_name,omitempty`) likewise carries the site's phase name, stored on `CloudMatchPlacement.PhaseName` and refreshed the same way, because a site's phase IDs need not match the cloud's game design (a site that adds a Showcase as phase 1 shifts every later ID, and by ID alone the cloud labelled its Showcase "Seeding" and its Seeding "Wildcard"); `State` as a plain `uint`, since the wire type cannot reference the game module's `MatchState` enum; `ContestScorecardValue`). The onsite `PushContestData` method converts `[]game.ContestPlacement` (from `ExportContestData`) to `[]cloud.ContestPlacement` and calls the client. The cloud storage models (`CloudMatchPlacement`, `CloudScorecardValue`) live in the game module and are migrated in both scopes (empty on onsite, harmless).

### Cloud Schedules (cloud)

`GET /ui/mod/game/schedules` (cloud scope only; a public "Schedules" child sits in the Game nav after "Scorecards") lists the pushed schedules, one row per (contest, phase) of `CloudMatchPlacement`.
- **Query:** `contest_id, phase_id, COUNT(DISTINCT match), COUNT(DISTINCT team_id)` grouped by contest and phase, with an optional `contest_id` facet (`cloudContestOptions`).
- **Paging:** in Go after grouping (the groups are few) with `web.PageParams`, `pageWindow` and `filtersQS`, like the scorecards page.
- **Columns:** Contest, Phase, Matches, Teams, and a View button.
- **Template:** `views/game/cloud_schedules.p2`.

`GET /ui/mod/game/schedules/{contest}/{phase}` (public) renders one pushed schedule with the **onsite** template `views/game/schedule.p2`, so cloud and onsite tables are identical.
- **Fields:** the pushed `FieldName` (`cloudFieldName`, `Field <id>` fallback).
- **Positions:** the cloud's own `FieldPosition` rows, whose IDs match the sites' because both come from the shared game file. A pushed position the cloud lacks gets a `Position <id>` column (colour `cccccc`) so its teams are not dropped.
- **Phase name:** the pushed `PhaseName` (`cloudPhaseName`), falling back to `cloudPhaseNames` (the cloud's own phase of that ID) and then `Phase <id>` for a push from a site that predates it. The schedules list takes the group's name with `MAX(phase_name)`.
- **Rows:** built by the shared `buildScheduleRows`. There is no completed-match filtering (the cloud has no active phase).
- **Contest name:** passed as `contestName` and shown as a subtitle. The template renders it only when set, so onsite pages are unchanged.
- **No placements:** the internal error page.

**Shared schedule rows** (`schedule.go`): `scheduleRow` (`Round` one-based, `Match`, `Placements` keyed `"<fieldID>-<positionID>"`, `Completed`) and `buildScheduleRows([]scheduleSlot)` are package-level. Both the onsite `uiViewPhaseSchedule` and the cloud detail page map their placements to `scheduleSlot`s. `buildScheduleRows` sorts by match/field/position itself (the onsite query has no `ORDER BY`), so rows never depend on insertion order.

### Cloud Scorecards Lookup (cloud)

`GET /ui/mod/game/scorecards` (cloud scope only; a "Scorecards" child sits in the Game nav) is a read-only lookup of the pushed scorecards (`CloudMatchPlacement` + `CloudScorecardValue`), keyed by team. The page is **unguarded** and public: its route and its "Scorecards" nav child carry no permission, so logged-out visitors can use it (the cloud landing page points them to it) and uses the same filtering mechanism as the team list page: a single `cond`/`args` pair shared by the `Count` and paged `Find` on the `gorm.G[CloudMatchPlacement]` chain, `web.PageParams` paging, a radius-2 `pageWindow`, and `filtersQS` (query minus `page`) preserved in the pager links.

- **Filters** (query params, all optional, combined with AND): `q` searches `team_name LIKE %q% OR CAST(team_id AS TEXT) LIKE %q%`; `contest_id` is an exact facet; `state` is an exact facet on the stored `uint` state.
- **Facet options**: the contest dropdown lists distinct `contest_id` values from the placements, with names read best-effort from the `contests` table via a local `contestNameRow` struct (`TableName() == "contests"`, so the game module never imports `modules/contest`); a missing table or row falls back to `Contest <id>`. The state dropdown lists the package-level `MatchStates` slice.
- **Columns**: Team, Contest (best-effort name from the `contests` table, `Contest <id>` fallback), Phase (the pushed `PhaseName` via `cloudPhaseName`; for a push without one, best-effort name from the cloud's own `GamePhase` rows by the stored site phase ID, loaded once per page, then `Phase <id>`), Round (stored zero-indexed, displayed with `|add:1` in the template, matching the onsite schedule page's one-based display), Match, State (pre-computed `MatchState(p.State).String()`, since pongo2 cannot do the conversion), Score, and a View button linking to the detail page. The per-element scorecard values are deliberately not shown here; they live on the detail page.
- **Detail page**: `GET /ui/mod/game/scorecards/{id}` (also unguarded) renders one pushed scorecard read-only using the existing onsite scorecard template (`views/game/scorecard.p2` → `partials/scorecard.p2`) with `edit_disable: true` (inputs disabled, no Submit button). The cloud stores only the site's own IDs, so the `MatchInfo` the template expects is synthesized from the `CloudMatchPlacement`. The field name is the pushed `FieldName` (`cloudFieldName`, `Field <id>` fallback; the cloud's own `Field` rows are never consulted, because fields are created per site and the IDs don't correspond). The phase name is the pushed `PhaseName`; for a push without one, phase and position names use best-effort lookups against the cloud's own game design (`GamePhase`/`FieldPosition` by the stored ID), and a miss falls back to `Phase <id>` or `Position <id>` (default `Color2` `cccccc`). The element design is the cloud's `GameElement` (preloaded `States`/`States.Values`) and the values are the placement's `CloudScorecardValue` rows keyed `EID_SID` into `ScorecardData`; a pushed element key not in the current design simply renders no widget. A missing placement renders `errors/internal.p2` (HTTP 200, like every `DoTemplate` error path).
- **Chain gotcha**: `gorm.G[T]().Where()` returns `ChainInterface[T]`, not `Interface[T]`, so the shared chain is seeded with a no-op `Scopes(func(*gorm.Statement) {})` to obtain a `ChainInterface[T]` base (`CloudMatchPlacement` has no relations, so `Preload` is not a safe substitute).
- **Template**: `views/game/cloud_scorecards.p2` mirrors `team/list.p2` (GET filter form with no `page` field, total line, empty state, inline Bulma pager).

## Dependencies

| Package | Purpose |
|---------|---------|
| `github.com/go-chi/chi/v5` | HTTP router |
| `github.com/spf13/cobra` | CLI framework |
| `github.com/flosch/pongo2/v6` | Templating engine |
| `gorm.io/gorm` + `gorm.io/driver/sqlite` + `gorm.io/driver/postgres` | ORM + SQLite/PostgreSQL drivers |
| `github.com/the-maldridge/authware` | Authentication framework |
| `github.com/coder/websocket` | Websocket server (event bus export) |
| `github.com/gopxl/beep/v2` | Sound effect decoding and playback (pkg/sfx; audio device via `oto`, no CGO needed; pkg/announcer drives it) |
| `github.com/jedib0t/go-pretty/v6` | Table rendering (CLI) |
| `golang.org/x/crypto/bcrypt` | Password hashing |
| `github.com/gogpu/systray` | System tray applet (`onsite tray`, pure Go / zero CGO) |
| Bulma CSS 1.0.4 (CDN) | Frontend UI framework |

## Build & Deploy

### Dockerfile

- **Stages**:
  1. `busybox` downloads Bulma 1.0.4 (`bulma.min.css`, git-ignored) into `pkg/web/ui/static/css/`.
  2. `golang:1.26-alpine` builds the binary.
  3. `scratch` holds the final image.
- **CGO**: Enabled for SQLite (`CGO_ENABLED=1`; `gorm.io/driver/sqlite` wraps the cgo `mattn/go-sqlite3`)
- **Static linking**: `-extldflags '-static'` (required for the `scratch` image)
- **Build info**: build args `VERSION` (default `dev`), `COMMIT` (default `UNKNOWN`) and `BUILD_DATE` (default `UNKNOWN`) are passed to `pkg/buildinfo` via `-X` ldflags. A plain `docker build .` therefore reports `dev`.
- **Entrypoint**: `tini-static` init system
- **TLS roots**: `scratch` has no CA bundle, so `main.go` blank-imports `golang.org/x/crypto/x509roots/fallback`, which embeds the Mozilla roots and is used only when the host has no system root store. Without it the `pkg/cloud` client cannot verify `GAMEDAY_CLOUD` over HTTPS inside the image.
- **Local CI-equivalent builds**: `.devops/bin/docker-build` passes the same `VERSION`/`COMMIT`/`BUILD_DATE` build args as the release workflow and builds from `git archive` of a ref (default `HEAD`); `-d` builds the working tree instead (ignored files excluded), versioned `<short sha>-dirty`.
- **Data dir**: `ENV GAMEDAY_DB=/data/gameday.db`
- **Volume**: Expected mount at `/data`

### Releases (`.github/workflows/release.yml`, `.goreleaser.yaml`)

Pushing a `v*` tag runs two jobs:
- **`goreleaser`** (`release --clean`) builds linux/windows amd64/arm64 archives with the buildinfo ldflags (`{{.Version}}`, `{{.Commit}}`, `{{.Date}}`).
- **`docker`** builds and pushes `ghcr.io/gizmo-platform/gameday:<tag>`. It passes the build args so the image reports the same values as the goreleaser binaries:
  - `VERSION` is the tag without its leading `v`;
  - `COMMIT` is `github.sha` (full SHA);
  - `BUILD_DATE` is RFC 3339 UTC.

Snapshot builds (`goreleaser build --snapshot`) use `snapshot.version_template: "{{ .ShortCommit }}"`, so their version is the short commit hash.

### Build Flags

```bash
ldflags="-X github.com/gizmo-platform/gameday/pkg/buildinfo.Version=1.0.0 \
         -X github.com/gizmo-platform/gameday/pkg/buildinfo.Commit=abc1234 \
         -X github.com/gizmo-platform/gameday/pkg/buildinfo.BuildDate=2026-01-01"
```

## Environment Variables

| Variable | Default | Purpose |
|----------|---------|---------|
| `GAMEDAY_DB` | `gameday.db` | SQLite database path (fallback default for all entrypoints) |
| `GAMEDAY_DB_DRIVER` | `sqlite` | Database driver: `sqlite` or `postgres` (see Generic DB Helpers) |
| `GAMEDAY_DB_DSN` | — | PostgreSQL DSN, used when `GAMEDAY_DB_DRIVER=postgres` (e.g. `postgres://user:pass@host:5432/db?sslmode=...`) |
| `GAMEDAY_ONSITE_DB` | — | SQLite path for `onsite serve` (overrides `GAMEDAY_DB` when set) |
| `GAMEDAY_CLOUD_DB` | `gameday_cloud.db` | SQLite path for `cloud serve` (local DB file; distinct from `GAMEDAY_CLOUD`, which is the base URL the `pkg/cloud` client dials) |
| `GAMEDAY_CLOUD` | `https://gameday.gizmoplatform.org` | Base URL of the cloud instance for the `pkg/cloud` client (see Cloud Client) |
| `GAMEDAY_CLOUD_TOKEN` | — | Bearer token attached to every `pkg/cloud` client request when set; an explicit `WithAuthenticator`/`WithBasicAuth`/`WithBearerToken` option takes precedence |
| `GAMEDAY_SFX` | — | Directory of sound effect files replacing the embedded `pkg/sfx` library (read once by `sfx.New`; a non-directory falls back to the embedded sounds) |
| `GAMEDAY_SERVER` | `http://localhost:$GAMEDAY_PORT` | Base URL of the gameday server whose event stream `onsite sfx` and `onsite tray` announce (e.g. `http://192.168.1.10:8080`); see Announcer |
| `GAMEDAY_ADVERTISE_ADDR` | — | Onsite landing page: the address other computers should use to reach this server (`ip`, `ip:port`, or `http://host:port/`; the listen port is appended when absent). Overrides interface enumeration; needed behind Docker/NAT |
| `GAMEDAY_CLOUD_WELCOME_MSG` | — | Cloud landing page welcome message (plain text, HTML-escaped, newlines kept, read per request) |
| `GAMEDAY_PORT` | `8080` | Port for `onsite serve` / `cloud serve`; also the port `onsite sfx` / `onsite tray` announce by default when `GAMEDAY_SERVER` is unset |
| `GAMEDAY_BEST_DRIVERS` | off | Turns on the BEST driver roster beta (roster pages, driver rotation on sheets, grid and queue plates); any `strconv.ParseBool` true value enables it (see Driver Rotation under BEST) |
| `GAMEDAY_MODULES` | — | Comma-separated whitelist of optional modules to load in addition to required ones |
| `LOG_LEVEL` | — | `slog` level (DEBUG, INFO, WARN, ERROR) |
| `GAMEDAY_ADMIN_INIT_PW` | `"GameOn!"` | Default admin password on first boot |
| `AUTHWARE_BASIC_MECHS` | `gameday` | Authware backend selection (set automatically if unset) |
| `AUTHWARE_TOKEN_MECHS` | `gameday` | Authware token (Bearer) backend selection (set automatically if unset) |

## Testing

- **Location**: `pkg/cloud/client_test.go`, `pkg/cloud/teams_role_test.go`, `pkg/db/db_test.go`, `pkg/schedgen/bid_test.go`, `pkg/schedgen/division_test.go`, `pkg/schedgen/anneal_test.go`, `pkg/schedgen/baked_test.go`, `pkg/schedgen/degradation_test.go`, `pkg/schedgen/fairness_test.go`, `pkg/schedgen/field_spread_test.go`, `pkg/schedgen/packing_test.go`, `internal/cmd/bake_schedules_test.go`, `pkg/event/bus_test.go`, `pkg/event/handler_test.go`, `pkg/announcer/announcer_test.go`, `pkg/sfx/sfx_test.go`, `internal/cmd/onsite_sfx_test.go`, `internal/cmd/onsite_tray_test.go`, `pkg/web/error_templates_test.go`, `pkg/web/body_test.go`, `pkg/web/tmpl_debug_test.go`, `pkg/web/eventbus_test.go`, `pkg/web/users_test.go`, `pkg/web/tokens_test.go`, `pkg/web/admin_test.go`, `pkg/web/landing_test.go`, `modules/game/lint_test.go`, `modules/game/lint_simulate_test.go`, `modules/game/advancement_test.go`, `modules/game/advancement_division_pool_test.go`, `modules/game/advancement_roster_division_test.go`, `modules/game/advancement_suppress_source_test.go`, `modules/game/when_test.go`, `modules/game/when_division_suppression_test.go`, `modules/game/filter_participation_role_test.go`, `modules/game/lint_participation_role_test.go`, `modules/game/clock_test.go`, `modules/game/clock_match_test.go`, `modules/game/cloud_test.go`, `modules/game/cloud_scorecards_test.go`, `modules/game/contest_key_test.go`, `modules/game/push_test.go`, `modules/game/scorecard_test.go`, `modules/game/cloud_schedules_test.go`, `modules/game/autopush_test.go`, `modules/game/division_aware_test.go`, `modules/game/phase_rankings_test.go`, `modules/game/byte2bite_test.go`, `modules/game/schedule_gate_test.go`, `modules/game/schedule_width_test.go`, `modules/game/packing_test.go`, `modules/game/cleardata_test.go`, `modules/game/field_plates_test.go`, `modules/game/match_plates_test.go`, `modules/game/queue_plates_test.go`, `modules/game/plates_mode_test.go`, `modules/game/team_schedule_test.go`, `modules/game/scoreboard_test.go`, `modules/team/team_test.go`, `modules/team/region_test.go`, `modules/team/roles_test.go`, `modules/team/team_role_test.go`, `modules/team/packing_test.go`, `modules/team/static_division_test.go`, `modules/team/scope_order_test.go`, `modules/contest/contest_test.go`, `modules/contest/onsite_test.go`, `modules/contest/onsite_role_test.go`, `modules/contest/roster_role_test.go`, `modules/contest/cleardata_test.go`, `modules/best/scores_test.go`, `modules/best/awards_test.go`, `modules/best/roles_test.go`, `modules/best/performance_test.go`, `modules/best/best_award_test.go`, `modules/best/game_award_test.go`, `modules/best/advancement_test.go`, `modules/best/final_test.go`, `modules/best/semifinal_test.go`, `modules/best/tiebreaker_test.go`, `modules/best/drivers_test.go`, `modules/game/drivers_test.go`, `modules/game/schedule_show_test.go`, `modules/game/field_form_test.go`, `modules/drivers_test.go`, `modules/best/rotation_test.go`, `modules/best/xlsx_import_test.go`, `modules/best/cloud_scope_test.go`
- **Pattern**: Table-driven / config-driven tests using `schedgen.Config`; in-DB tests build a module via `newTestModule(t, opts...)` (a fresh temp-dir SQLite DB + a `web.Server`, optionally with `web.EventBus`) and exercise handlers or bus events directly
- **Coverage**: BIBD smoke test (v=7, k=3 Steiner Triple System), larger team test (13 teams), degenerate case (teams < block size), division interleaving, mobile navbar (burger as the last brand child targeting the `navbar-menu` that wraps start/end, toggle script loaded), footer (present on base pages in every scope with the credit line and build version, `noprint`, docked-footer body class), landing page (interface filtering keeps real IPv4 interfaces and drops loopback/link-local/IPv6/down/docker/bridge/veth/virbr, `GAMEDAY_ADVERTISE_ADDR` override with port appending, onsite logged-out login notice + URLs, logged-in user line, no-address hint, cloud welcome message escaped exactly once with line breaks kept, scorecards hint only when logged out, blank message fallback, no box without a scope), profile permissions page (`groupPermissions` module/grant ordering, one title-cased fieldset per module, title-cased grant checkboxes checked only for held grants, checkbox submit replaces the profile's permissions), error template rendering (incl. `DoTemplate` rendering `error` values as their HTML-escaped message for plain, wrapped, and pointer-receiver errors, a `<script>` payload escaped, typed-nil errors rendering empty, an empty message rendering "unknown error", and adapted errors staying true in `{% if %}`), request body decoding (no encoding and `identity` passing through, gzip bodies decompressed, encoding matched case- and space-insensitively, a corrupt gzip stream and an unsupported coding reported as errors, the underlying body closed exactly once), debug template loading, advancement filters (roster/scoreboard sourcing, exclude-then-include, tie-breaking, `SliceExpr` `len(Roster)` sees the full roster after an exclude, a `Roster` include does not re-advance blocked teams), division-scoped advancement pools and expressions (a division pass's roster pool selects and records only that division's teams, the select-teams page renders one determination row per team across all per-division passes of a division-aware phase, filter `When`, phase `Suppress`, and `SliceExpr` each see the division's roster on a division pass and the whole field's roster on a whole-field pass, `filterContext` scopes Roster/Remaining/Pool to the division while the blocklist prunes only Remaining), derived source suppression (a filter reading a suppressed source is skipped with zero Apply calls, no candidates, and no determinations below its threshold and runs normally at or above it, a suppressed source does not block the consumer's readiness while a running source still demands complete-and-frozen, `When: true` cannot resurrect a filter on a suppressed source, a suppressed source with a legacy mirror `When` stays ready, a source with no `Suppress` keeps classic run-and-block behavior, and the select-teams page renders a notification naming the suppressed source and its `SuppressMsg`), lint advancement simulation (typed compile accepts authored expressions and names `len(Rosters)`-style typos, a non-bool `When`, and a non-int `SliceExpr`; sweep boundaries land on 7/8/9 and 31/32/33 plus the 1–3 defaults; the exactly-8 degenerate wildcard pins exactly one problem naming roster size 8 with size 9 clean; a never-running filter is reported once as no-entrants naming every affected size; a `Scoreboard[3]` runtime crash is reported once merged for the crashing sizes; role phases and their dependents are noted without problems; a readiness stub is substituted, disclosed in a note, and restored to the registry; `LintRedundancyNotes` names only mirror-`When` filters), byte2bite phase flow (6 teams: Wildcard suppressed and Semifinals schedulable straight from Seeding with all 6; exactly 8 teams: the boundary — Wildcard suppressed and Semifinals take all 8 directly; 10 teams: Wildcard takes the 3 non-top-7 teams and Semifinals take 8; 40 teams: Wildcard takes 8 and Semifinals take 16; uses a stub `BESTNotebook` filter), schedule readiness gate (blocking `CanRun` verdict lands the rule-named reason in `AdvancementReadiness.Reasons`, a `CanRun` error degrades to not-ready without failing the call, multiple blockers collect in filter order, an unready source phase blocks once without the filter's own `CanRun` being asked, a `When: false` filter never invokes `CanRun`, filters without the readiness interface are always ready, non-contiguous source phase IDs resolve the correct source (regression), `phaseSequence` dependency order with ID tie-breaks and cycle fallback, select-teams/preview/accept all render the blocked page and create nothing while blocked, `?override=1` unlocks the non-inert manual picker and the accept carries the override, phase list renders the disabled control with title + help line for a blocked next-up phase and no control for phases behind it, BEST `NotebookAdvancement.CanRun` verdicts for no scores / tie-breaker-only scores / one notebook score / empty scope, `notebookScope` scoreboard-over-pool scoping), phase score stats (min/max/avg with the MatchPlacement reported for the extremes, empty-phase zero result, lowest-ID tie-break; runs on SQLite by default and on Postgres when `GAMEDAY_TEST_PG_DSN` is set), phase score stats page (admin render with min/max team names, scores, and source Match/Field cells, GAME:ADMIN guard blocks non-admins, back links resolve), phase rankings page (frozen phase renders every team unpaginated in score order, division-aware phase renders one table per division with ranks restarting at 1, anonymous users get 401 with no permission named, unfrozen phase refused, phase list shows the Rankings button after Stats only for frozen phases and logged-in users), default field seeding (Migrate guarantees a `Field 1` row and is idempotent on re-run), match clock (YAML parse, settings round-trip, start/cancel, auto-stop with hurry/end events, guard against double-start/cancel-when-idle, page rendering), clock-driven match transitions (target selection, start/end/auto-stop/cancel state flow, the end of a run leaving a placement scored mid-run Complete, operator next-match override, flag-off no-op, Scorable-left-alone, stale Running/Queued reset, start rejection paths, transitions panel round-trip), admin team list (pagination, division/region facets, role facet (each registered role, an unregistered stored role, `Standard` matching empty and `NULL` roles, combined with a division facet, the select offering Standard, registered and stored roles with the submitted one selected, pager links keeping `role`), combined filters, filtered pagination, filter state preserved in pager links, no-match empty state), db driver selection (postgres-without-DSN error, unknown-driver error, env-gated Postgres integration test on `GAMEDAY_TEST_PG_DSN`: migrate + upsert round-trip), user deletion (deletes the user's API tokens, then the user, clears the profile's `profile_permissions` join rows, then deletes the profile; runs on SQLite by default and on Postgres when `GAMEDAY_TEST_PG_DSN` is set, where the old profile-first ordering fails with an FK violation), API tokens (token authenticator resolves a valid token to the owning user's login and rejects unknown tokens, user delete cascades to the user's tokens, token create stores only the hash and renders the one-time plaintext, end-to-end Bearer auth through the full router: a valid token for the bootstrap admin renders the CORE:ADMIN-guarded user list, a bogus token gets 401, and no credentials get the unauthorized page), game cloud import Postgres FK (multi-phase `byte2bite.yml` fixture with advancement filters imports cleanly on Postgres, where the `game_phase_id` FK is enforced; runs on SQLite by default and on Postgres when `GAMEDAY_TEST_PG_DSN` is set), cloud client (JSON decode, query encoding, error vs network-failure distinction, env/default base URL, basic-auth header, bearer-token header, env-var bearer token (GAMEDAY_CLOUD_TOKEN) with explicit-option precedence, regions/teams round-trips, raw-bytes game file round-trip, JSON error body parsing (the `error` field is extracted into `Error.Message`, non-JSON bodies fall back to the trimmed raw body, request bodies sent gzip-compressed with `Content-Encoding: gzip` and decompressing back to the pushed JSON (with the compressed body smaller than the plain one), `WithRequestCompression(false)` sending plain JSON with no `Content-Encoding`)), team cloud import (public regions/teams JSON endpoints incl. unknown-region 404, end-to-end region import with division defaulting, idempotent re-import that updates in place without duplicating and preserves `disabled`, cloud-failure path that writes nothing), game cloud import (end-to-end import via shared `applyGameConfig` incl. advancement filter, regenerated scorecard exprs, and clock section, idempotent re-import, cloud-failure path that writes nothing, public YAML export with runtime state stripped and round-trip parse, cloud-scoped configuration/setup screens incl. setup upload round-trip and onsite-only routes staying unregistered), setup runtime-flag preservation (re-upload keeps a stored phase's Active/Frozen/HideScores while applying design edits, a brand-new phase keeps the file's flags), contest (roster page filters for a logged-out visitor: name search ignoring case, number search, division, region, `Standard`/registered/unregistered-stored roster roles, combined filters, a no-match empty state and the `N of M teams` line; filter selects built from the roster's own divisions and regions with submitted values kept selected; admin row controls kept on a filtered page; cloud contest list + per-contest roster JSON endpoints, My Contest selection storing the cloud ID and re-select replacing the row, CONTEST:ADMIN guard, selection auto-import: roster imported when the local team list is empty and skipped when teams exist, cloud game imported when no `GamePhase` rows exist and skipped when a game is loaded, all against a fake cloud server), contest frozen-ness (freeze/unfreeze round-trip with the list page showing the state and offering the opposite action, CONTEST:ADMIN guard on both transitions leaving the flag untouched, a frozen contest refusing edit/delete and every roster mutation with the reason named and nothing written while staying readable, unfreezing restoring mutations, the public contest list carrying `frozen`, My Contest annotating a cloud-frozen contest in the option list and warning about the selected contest), cloud upload frozen-ness (frozen contest refused with 409 plus a JSON reason while another contest still accepts, unfrozen contest accepted, a cloud with no contests table still accepting), clearing contest data — game side (`ContestDataCounts` grouping per contest with labelled placement/value counts and an absent contest absent from the map, counts and clear both empty-without-error when the cloud tables do not exist, `ClearContestData` removing exactly the contest's placements and values and returning their count, another contest's rows and no orphaned `cloud_scorecard_values` surviving, contest 0 refused with `errNoContest`, a clearer failing inside a transaction rolling the delete back) — and contest side (cross-module clear through real `game` deps erasing both tables for the target contest only while the contest record survives and the redirect carries the row total and ID, a name mismatch of any kind (wrong, wrong case, missing, partial) redirecting with `clear_error=name` and deleting nothing, a name with spaces and punctuation clearing when typed correctly, a frozen contest refused with the reason named and rows unchanged, an ungranted request denied with nothing removed, an unknown contest ID landing on the error page, a `nil`-deps module clearing zero rows successfully, a second clear reporting `cleared=0`, the list page rendering the itemized modal and an enabled button only for the contest with stored rows and `is-disabled` otherwise, and the success notification naming the contest with an unknown `cleared_for` ID still rendering), contest keying (schedule preview candidate placements carry the selected contest ID, zero when no contest is selected, scorecard submit mirrors the placement's ContestID onto the MatchScore, ExportContestData returns portable placements with team name, score, and scorecard values for a contest and an empty slice for an unknown contest ID), cloud game push (end-to-end push with fake cloud server verifying path, payload fields, a gzip `Content-Encoding` on the wire, and success redirect, cloud endpoint stores placements + scorecard values keyed by contest ID, upload body coding (a gzip body decompressed and stored, plain and `identity` bodies stored, an unsupported coding refused with a JSON 415 and nothing stored, a gzip header on plain bytes refused, a truncated gzip stream refused with 400), idempotent re-push replaces in place, GAME:SYNCHRONIZE guard rejects ungranted and unauthenticated profiles without writing (JSON `{"error": ...}` denial body for `Accept: application/json` requests, HTML page otherwise), no-contest guard shows warning/danger and sends nothing, cloud-failure path shows danger with the cloud's error message, unauthenticated push against a real cloud instance (no token) surfaces the guard's 401 as a clean danger error (the parsed JSON message, not the HTML denial page) instead of a false success, cloud endpoint writes a JSON error body on bad contest ID and malformed body without storing, DoJSON round-trip with Content-Type, nil-body sends no Content-Type, PushContestData client round-trip), automatic cloud push on scorecard submit (submit pushes the contest's data with the new score and values, no contest selected → no push, a failing cloud still saves the score and redirects, overlapping submits during an in-flight push coalesce into a single follow-up push carrying the latest score; race-detector clean), scorecard submit errors (a non-numeric value and a non-integer expression result each render the error page without redirecting, roll back to the previous score and values, and push nothing), frozen phase scorecards (a submit to a frozen phase is refused with 409 naming the phase while the stored score, scorecard value, and match state all survive and nothing is pushed, an open phase still accepts the edit, stores the new score, and pushes, and the scorecard page renders the frozen notice with disabled widgets and no Submit button for a referee while an open phase renders an editable form), cloud schedules (list with one row per contest/phase and match/team counts, anonymous access, contest facet with names, empty state, pagination keeping the contest filter, detail page rendering the onsite schedule template with pushed field names, cloud position names and colours, a `Position <id>` placeholder column, one-based rounds and matches in order, missing schedule error page, routes absent onsite), shared `buildScheduleRows` (match ordering regardless of input order, one-based rounds, placement keys, Completed only when all slots are terminal) and the onsite schedule page rendering out-of-order placements in order, field name push (payload carries `field_name`, stored and updated in place on re-push, scorecard detail shows the pushed name and falls back to `Field <id>` rather than the cloud's own field), phase name push (payload carries the site's phase name, `phase_name` omitted from the wire when empty, stored and refreshed on re-push and cleared by a push without one, the schedules list, schedule detail, scorecards list and scorecard detail all labelling a phase with the pushed name over the cloud's own phase of the same ID while a nameless push falls back to the cloud's lookup), cloud scorecards lookup (empty state, list with team/contest/placement columns and a View button, phase column with name from the cloud game design and `Phase <id>` fallback, contest facet name from the contests table with fallback, team name/number search, contest and state facets, combined filters, pagination with pager links, filter state preserved in pager links, unguarded page accessible to a bare profile, detail page rendering the existing scorecard template read-only with the pushed values and disabled inputs, detail page for a missing placement rendering the internal error page), game division awareness (`DivisionAware()` false with no phases and with only non-division-aware phases, true once a `DivisionAware: true` phase exists), phase roles (built-in roles valid, empty role valid, `RegisterPhaseRole` panics on empty/duplicate, `PhaseRoles()` sorted without the empty role, lint rejects an unknown `Role` and accepts built-ins plus BEST's `Wildcard`), participation roles (`ParseParticipationRole` and `normalizeImportedRole` tables collapsing the `Standard` display token to the empty role and rejecting unknown spellings, registry valid/panics-on-empty-or-duplicate/sorted with `Standard` deliberately absent from it, BEST's `init` registering `RookieBowl` and `InnovationLeague` into the registry so both scopes share the vocabulary, team edit-form set/switch/clear with an unknown submitted role clamped to empty, the edit form re-selecting a stored role even when unregistered, CSV `Role` column normalized with unknowns stored verbatim, a re-import never overwriting an onsite-set role, roster set-role round-trip with the `CONTEST:ADMIN` guard, frozen refusal naming `frozen`, and not-on-roster refusal, roster add carrying a role with unknown-role refusal, the roster page rendering admin role selects and read-only tags for anonymous visitors, the cloud roster endpoint carrying `role` with `omitempty` both-directions compatibility, `TeamInfo.Role` wire marshal with and without the key, My Contest selection landing roster roles on imported teams, the `ParticipationRole` advancement filter's rule parsing, Include/Exclude pool matching, `Standard` matching untagged teams, and bad-rule hard errors, the full pipeline advancing 4 of 6 teams through a `Roster` include then `ParticipationRole` exclude, and `LintConfig` rule lint accepting valid rules while naming unknown roles and empty rules), `PhaseRankings` by role (role filter with identity fields populated, `frozenOnly` skipping unfrozen phases, same-role phases in ID order, empty role matching only unassigned phases, unknown role yielding an empty slice, division aware phase yielding one entry per division with teams and none for empty divisions), BEST scores page low-category warning (`lowScoreCategories` verdicts: no teams, unscored categories silent, a whole category under 33% flagged once with its entered count and threshold, a highest score of exactly 33% clearing it, partially scored categories judged on entered scores only, warning rendered naming the low category but not a healthy one), BEST awards (category awards ranked as one overall field across divisions even when a division-aware phase exists, the BEST Award ranked per division in a division-aware game with an undivided team in its own "Unassigned" group, single "Overall" ranking when no phase is division aware, dense ranking with co-winners sharing a rank, canonical tie-break chain notebook → marketing → poster → video with team number as ordering-only last resort, an undivided team ranked in the overall category field, podium/complete split, awards page render and BEST:ADMIN guard), BEST Game Award (ranks 1 through 4 from the frozen `Final`-role phase and shows all four places inline with plain numeric ranks like the other awards, `More` false once every awarded place is inline and true when a team falls outside them, no groups when no phase carries the role or when the final is unfrozen, one group per division with ranks restarting at 1 for a division aware final, Game Award rendering ahead of the category awards, no special place titles rendered), BEST Robot Performance (linear rank→points mapping 250→5 with whole-point rounding and edge cases for one- and two-team fields and out-of-range ranks, flat seeding phase ranked as one field when the award is overall (a two-division field earns 250→25 across every team, ties across divisions preserved) and regrouped per division when the award is per division so a small division's top team still earns 250, end to end through `computeAwards` with and without a division aware phase, ties in the phase preserved as identical points, division aware phase unchanged by the regroup, undivided teams bucketed together, derivation state `noGameModule`/`noPhase`/`notFrozen`/`ready` with the phase name surfaced, error propagation, end-to-end derivation from a frozen `Seeding`-role phase), BEST Award composite (all-five-components eligibility gate counting an absent value rather than 0, exact 1000-point total, disabled teams neither ranked nor diagnosed, diagnosis notes for every unavailable Robot Performance state plus the per-division split note, award registry order best→game→notebook→marketing→poster→video, `Diagnosed` flag set only for the BEST Award with five component column headers like `Notebook /300` and `Robot Performance /250`, end-to-end ranking from a frozen seeding phase, awards page eligibility panel and incomplete-eligibility notice, scores page Total footnote), scorecard list filters (saved-filter cookie applies its phase/field/position/state scopes, unmarshalling the cookie never corrupts the package-level `MatchStates` list the filter form renders, all seven state checkboxes survive a saved filter, no-cookie requests fall back to all states, clear action expires the cookie and restores the full view), scorecard list score column (Score column header present, a `Complete` placement renders its score in its own row, a `Scorable` placement renders the `&mdash;` placeholder rather than a bare 0, proving the dash is keyed on state), cloud scorecards list score column (a pushed `Complete` placement renders its score, a pushed `Scheduled` placement with a zero score renders `&mdash;` and never `<td>0</td>`), scorecard position row banding (`bandScorecardRows` unit cases: two interleaved positions never band, a single position alternates primary/alternate/primary, a new position group restarts on the primary color, empty list is safe, and end-to-end that a both-positions listing renders only the primary colors while a saved single-position filter bands its stacked rows), dynamic position degradation (tier classification and opponent-ceiling arithmetic, candidate width ordering, solo→exact degradation for 9/1/4 with rounds=4, stays-full when all widths are solo / already exact / solo is avoidable only by losing ceiling coverage, multi-field 9/2/4, degenerate inputs, never picks solo when a better width exists, `BIBDTier` pairwise divisibility, generator tier function honored, `GenerateSchedule` integration: Annealed degrades and still validates and touches all physical positions, ceiling guard blocks degradation at rounds=3, exact fits keep width, a pinned width wins, non-degrading generators stay full width, BID degrades with every team present, `physicalPosition` rotation identity at full width and rotation otherwise, division interleave with mixed widths (9-team division degrades, 12-team stays 4, merged report degraded, per-round seats unique), baked width mismatch skipped, degraded bake→Marshal→Parse→Materialize round-trip using all physical positions, legacy artifacts without `active_positions` default to full width and `active_positions > positions` rejected), match width selector options (exact fit offers only Automatic; a ragged field offers Automatic, an explicit "always full matches" full-width pin, then each narrower width; a single-position field offers nothing to narrow to), BEST finals ignore width degradation (BESTFinals on a ragged shape stays full width with every match filled), schedule fairness metrics (`ConsecutiveSlots` and `WorstFieldSpread` measured on hand-built schedules, the back-to-back count staying silent on a one-wave-per-round shape and the spread staying 0 on a one-field event, `gapFloor()` dropping the pit-time floor when a round has fewer than `minMatchGap+1` waves and enforcing it at three waves, annealed 12/2/2 and 9/1/4 schedules landing at 0 consecutive slots with a field spread of at most 1, `BakeSchedule` recording both numbers into the artifact header through a `Marshal`/`ParseBaked`/`Materialize` round trip, and a legacy header without the fairness keys parsing as zero), plate render modes (`plateMode` resolving keyed by default, `bg=transparent` in any case, a truthy `matte`, and matte winning over a transparent background; field, match and queue plates each rendering the `plate-mode-*` class for every mode with the shared transparent and matte rules and wall-clock-aligned polling; position boxes marked `plate-solid` in both the server-painted markup and the JS re-render; the plates index linking Open, Transparent and Matte for every plate), video plates (current-match resolution: no active phase yields nothing, terminal-only matches skipped for the lowest remaining, a partly finished match stays current, segments keep position order regardless of insert order, other fields' matches ignored; plate page renders Color2 fills, black text and the field name, the bar is locked flush to the bottom edge full-width with an ellipsis floor, and every box in the bar takes the bar's font size, line-height and padding with no `align-self` override so the field name and the team names sit on one baseline, an idle plate renders no bar over the pinned pure-black background, an unknown field renders the internal error page; data endpoint current/idle JSON and JSON 404 for an unknown field; plates index lists every field with its Open link and a dash for idle fields; the Plates nav entry exists onsite without a permission and is absent on cloud), match plates (current-match resolution: no active phase yields nothing, lowest unfinished match across all fields with its round and phase name, a match waiting on scorecards gives way to the next, the running match winning over earlier Scorable matches and the plate moving to the queued match once the run ends, the next-match pointer followed between runs with another phase's pointer ignored, nothing once every match has been played, inactive phases are ignored; page renders the centered number and phase name over the pinned pure-black background with no graphic when idle; data endpoint current/idle JSON; the plates index carries the Match Plates section with its Open link), queue plates (offset resolution walks the clock's own target list: offsets 1, 2 and 3 name the queued match and the two behind it, offset 4 and beyond yield nothing, the running match never appears in its own queue, an offset below 1 yields nothing, the timekeeper's next-match pointer moves the reference (and a pointer belonging to another phase is ignored in favor of the auto rule), a match that has gone Scorable drops out so the queue steps up before its scorecard lands, and a fully scored phase yields nothing; plate resolution groups both fields of the queued match in field order with positions in schedule order, carries Color2 and the team number and name, labels offset 1 `IN QUEUE` and offset 3 `IN QUEUE 3 BACK`, and returns nothing past the end; the page paints the caption, match number, both field names, the queued teams' numbers and the Color2 fills over the pinned pure-black background, renders no graphic past the end, and lands on the error page naming the problem for an offset of 0 or a non-number; the data endpoint's current/idle JSON carries the offset, field rows, colors and teams, refuses a bad offset with a JSON 400, and follows the pointer when the timekeeper moves it; `queuePlateOffset` table over accepted and rejected spellings; the plates index carries the Queue Plates section with its three Open links and the matches they name, switching to dashes once the phase is scored out), scoreboard (whole-field default naming its phase, `?division=` resolving exact, other-case, padded and numeric-ID values to the canonical division and naming an unknown one, `?by=division` giving one table per division with scores in division ID order with ranks from 1 and empty divisions dropped, `?division=` winning over `by=`, a board without `?phase=` naming the active phase even when it has no scores, hidden scores still naming the phase with no rows, the page carrying its title and slide script), team schedule sheets (`buildTeamSchedules` grouping one block per team in team-number order with rows in match order, opponents in "Playing With" never including the team itself or teams on another field in the same match number, one-based rounds; the page renders a sheet per team with its field and position names and names the phase on every sheet, stays portrait, marks only the first sheet `schedule-sheet-first` and classes the sheet table and its meta/players columns for the print rules, honors the repeatable `?team=` filter and says so when nothing matches, keeps completed matches on the sheets for the active phase, and shows the empty state for a phase with no placements), division-aware phase suppression (a phase suppressed for only the small divisions is **not** fully suppressed and stays schedulable with a note naming just those divisions and carrying the `SuppressMsg`, while an unsuppressed division's verdict never appears in the note, all divisions suppressed yields a blocking verdict, a whole-field phase answers once with the empty-string division, `teamsExcludingSuppressedDivisions` drops only the out divisions' teams and is a no-op when nothing is suppressed, preview generates for the playing divisions only (the suppressed division's teams appear neither in the schedule nor in the team count) and still refuses a fully suppressed phase, select-teams omits the suppressed division's picker entries while keeping the rest and renders the notification naming the skipped division, and `phaseSchedulable` lets a filter that would only be needed in a suppressed division neither demand its source nor block the phase, with a no-`Suppress` control case so the verdict is not vacuous), packing groups — schedgen side (`partitionPackingBlocks` ordering by `(order, groupID)` with the implicit group's order and break forced to zero, a lone default block reporting no `PackBlocks` at all, block waves contiguous and never compacted across a boundary, `BreakBefore` reserving numbers no wave occupies, a zero-wave block contributing neither waves nor a break, `NoCompact` still vetoing merges inside a block, ungrouped divisions sharing the implicit block and playing before the authored ones, shuffled input configs producing identical output, mixed active widths inside a block keeping seats unique, and the ungrouped golden test pinning the pre-packing merge verbatim; weave side: golden unpinned shapes byte-identical to blocks, 4/4 alternating to `1,3,5,7`/`2,4,6,8` with the block-major walk holding, unequal packs exhausting without padding (`U O U O U U`), authored order deciding who leads the day, a shared field never mixing a pack within a wave, wave counts identical between layouts, each block's `Waves` list matching the schedule walk's concatenated numbering exactly (both layouts), and mixed-width packs keeping seats unique) — team side (pack group CRUD round-trips, the unique index keeping a division in one group with the form naming the group that already holds it, `BreakBefore` clamping to `maxPackBreak`, narrowing refused for a field the division is not pinned to, `DivisionPacking` keyed by division with ungrouped divisions absent, and the list page naming the divisions in no group) — and game side (`buildDivisionConfigs` threading pins to 0-based field indices plus group/order/break/name with ungrouped divisions carrying none, `(PackOrder, PackGroupID, ID)` config ordering, `NoCompact` travel, valid field narrowing to a single index with both stale-field cases refused with a warning naming the division and the field, group members sharing a field warned while disjoint members, other groups, and pin-less members stay silent, `bracketizationWarnings` firing only for the Semifinal/Final/Wildcard roles, naming the division, staying silent once the plan narrows the division to one pinned field and still firing for a stale or absent narrowing, `splitTeamsWithoutDivision`/`noDivisionWarning` leaving out and naming undivided teams while an all-undivided field is kept whole, an end-to-end preview with an undivided team sorted first generating for the divided teams only and naming the one left out, `flatMatchNumbers` dense without blocks and skipping break numbers with them while trailing waves continue dense, `scheduleWaves` play order and per-block rounds, `packBlockSummary` falling back to `Default` for a group name with divisions named from the phase's teams and fields taken from the block's own waves, `packCostLine` silent on equal cost and naming both counts otherwise, `divisionPacking` degrading to nil without a team module, and end to end a two-division phase whose packed preview writes placements numbered 1,1,2,2,4,4,5,5 with the block table and wave-cost line rendered and the accepted schedule page skipping the reserved 3 with no row and no band, where the same event unpacked numbers densely; weave side: `packLayoutFromForm` verdicts (absent/blocks/nonsense stay blocks, weave and odd casing weave) landing on `Schedule.Config` through `generateDivisionSchedule` with the block Waves lists `[1,2]/[4,5]` versus `[1,3]/[2,4]` and the declared break forced to zero under weave, an end-to-end woven preview numbering placements 1,1,2,2,3,3,4,4 with the scattered `1, 3` / `2, 4` block labels and the alternate-wave note rendered, no `pack_layout` resubmitted by the Accept form, and the accepted page in play order, `flatMatchNumbers` following woven `Waves` lists, `matchNumberLabel` ranges versus comma lists versus bare singles, `blockWaveCount` preferring `Waves` with a clamped range fallback, and the select-teams pack-layout select appearing only for a packed division-aware event)
, sfx (embedded library lists and plays every shipped sound, `GAMEDAY_SFX` directory replaces the library with unusable values falling back to embedded, `WithDir`/`WithFS` precedence over the environment, playback resamples a foreign sample rate to the output rate, a second `Play` replaces the first streamer, unknown names are `ErrNotFound` without opening the device, names with extensions resolve, decoded samples are cached and re-read nothing, a broken file is reported and a repaired file becomes playable, an unusable audio device is opened once and remembered process-wide, a device that fails to answer in time yields a retryable timeout and succeeds once it answers, sink close is idempotent and never closes an unopened device, player `Stop`/`Close` semantics, concurrent `Play` is race-clean, `Play` returns immediately while `PlayAndWait` is held until playback is silenced and reports `ErrNotFound` without opening the device, `Duration` reports a sound's length and every shipped sound is a short positive length), announcer (event→sound mapping and `EventTypes`, unmapped and replayed envelopes make no sound, a failing player does not stop the run, bus mode plays all four clock sounds and ignores other types, closing the bus ends the run cleanly, remote mode plays clock sounds over a real websocket handler, a dropped connection keeps being retried, a server that ignores the `types` filter has its junk frames skipped, `eventsURL` base handling with preserved query params and rejected addresses, `Validate`, `Run` reporting an unusable server, `DefaultServer` and the `GAMEDAY_SERVER` fallback, reconnect delay growth and cap), `onsite sfx` (name normalization across the spellings an operator types, sound resolution and unknown names, `--list`, command argument shape, every announcer sound exists in the library), grid cell composition (`?show=` parsing across comma lists, repeats, case, padding and unknown tokens with the name fallback; label order fixed as number · name · DN with DN dropped for a roster-less team; the grid unchanged by default, composing number + DN cells from the rotation, keeping the fixed order whatever the URL order, re-checking the chosen boxes, the CSV following `show`, a warning when DN is asked for without rosters, and DN computed before the completed-match filter so a later match keeps its number), driver rotation anchors (`RotationIndex` plain modulo with no anchors; `DriverAt` across a mid-phase deactivation keeping played matches on their driver, the due driver keeping the turn and the deactivated number skipped thereafter, and reading the live roster only in the latest epoch; a deactivation renumbering nobody and tagging the row inactive; deactivating the due driver passing the turn to the next active number, and the highest while due wrapping to #1; a later effective-from leaving earlier matches on the old rotation; reactivation rejoining in number order with the due driver kept; refusals for an earlier-than-latest change naming the match, an unknown driver, a driver already in the requested state, a bad effective-from and the last active driver; two deactivations at one match composing into one replaced anchor plus the base; Add issuing a number above inactive ones without reactivating them; add, remove and quick-set count carrying on from the due driver instead of `j mod N`; a pre-event deactivation anchoring once at index 0; `parseEffective` now/blank/index/out-of-range; `TeamRotationSlots` ordering without Exhibition or candidate placements, `Started` past Queued and `RotationNow` on the first unstarted match or just past the end; the team sheets following anchored epochs), driver rotation (offset table; offsets summing earlier phases with a no-show counted and Exhibition and candidate placements excluded; five drivers carrying #1–#3 in Seeding into #4, #5, #1 in the Semifinals and #2 in the Finals, with a Showcase played first rotating #1–#3 on its own and shifting nothing; an Exhibition phase ignoring anchors and walking the live active roster while the competitive phase follows the anchor; offsets following the `SelectFrom` dependency order rather than phase ID; no provider, empty rosters and a failing provider all yielding no assigner; team sheets rendering the Driver column, `#2 Alex` for a named driver, a dash for a team without a roster and the roster line, and no column without a provider; queue plate data and page naming the driver from the team's earlier matches in the phase; BEST `DisplayName` fallback for blank and whitespace names; quick-set count growing, shrinking with names kept, and clamping to 1–10; an unedited team reading as five unnamed drivers in the provider and list page with nothing stored, and the first name edit storing all five; Remove hidden and refused at one driver; the `(TeamID, Number)` unique index; the registered provider returning rosters in number order with `Named`; name save, add keeping typed names, remove dropping only the highest number, a non-numeric count writing nothing; the temporary XLSX roster import (numeric, shared and inline cells; name shortening, out-of-order and renumbered driver numbers, each skip reason; preview writing nothing and dropping last names; idempotent apply, grant and beta-flag guards; a mid-event resize keeping played matches' drivers), the beta flag (`GAMEDAY_BEST_DRIVERS` off leaving no provider, no Drivers nav child and 404 on the roster routes while scores still serve, and only true booleans turning it on); `BEST:DRIVERS` reaching the rosters but 403 on scores and awards, `BEST:ADMIN` reaching the rosters, no grant 403 with nothing written; the Drivers nav child carrying `BEST:DRIVERS`), tray clock switch (starts on, toggle stops and restarts the listener, no-listener switch stays off, applet cancellation stops the listener, `stop` waits for it, unusable `GAMEDAY_SERVER` yields an indicator-only switch, `titleCase` labels are readable, one test entry per library sound and none for an empty library)
- **Run**: `go test ./...`

### Test Fixtures

`test_data/*.yml` — YAML schedule test fixtures for 2-player and 4-player configurations, with/without objectives and divisions, plus `byte2bite.yml` (a 4-phase production game setup file with advancement filters and a Wildcard suppression for events of 8 teams or fewer, used by the Postgres FK import test and the byte2bite phase-flow tests). `test_data/*.csv` — team import fixtures (12 and 24-team datasets).

## Conventions

- **Naming**: Go standard (`CamelCase` types, `lowerCamelCase` locals, `PascalCase` exported)
- **Errors**: Custom error types (`UnknownGenerator`, `InvariantViolation`) with `Error() string`
- **Logging**: `log/slog` throughout; no structured logging library
- **HTTP handlers**: `uiView<Name>`, `uiView<Name>Submit` pattern
- **Templates**: `.p2` extension (Pongo2), per-module `ui/p2/views/<module>/` layout, Bulma CSS classes for styling
- **Pagination**: Consistent `Paginate(r)` scope usage
