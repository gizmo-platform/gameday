package cmd

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	_ "github.com/the-maldridge/authware/backend/htpasswd"

	"github.com/gizmo-platform/gameday/modules"
	"github.com/gizmo-platform/gameday/pkg/db"
	"github.com/gizmo-platform/gameday/pkg/event"
	"github.com/gizmo-platform/gameday/pkg/web"

	_ "github.com/gizmo-platform/gameday/modules/contest"
	// BEST is linked so its init()-registered participation roles and
	// static divisions are part of the cloud's vocabulary.  Its module is
	// optional and inert in this scope (see best.New).
	_ "github.com/gizmo-platform/gameday/modules/best"
	_ "github.com/gizmo-platform/gameday/modules/game"
	_ "github.com/gizmo-platform/gameday/modules/team"
)

var (
	cloudServeCmd = &cobra.Command{
		Use:   "serve",
		Short: "serve - Start a cloud webserver",
		Long:  cloudServeCmdLongDocs,
		Run:   cloudServeCmdRun,
	}

	cloudServeCmdLongDocs = `serve

Serve starts a webserver that will provide all of the cloud services that are handled by gameday.`

	cloudTemplateDebug bool
)

func init() {
	cloudCmd.AddCommand(cloudServeCmd)
	cloudServeCmd.Flags().BoolVar(
		&cloudTemplateDebug, "debug", false,
		"enable template debug mode (read templates from the source tree, re-ingest on every render)",
	)
}

func cloudServeCmdRun(c *cobra.Command, args []string) {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	port := "8080"
	if p := os.Getenv("GAMEDAY_PORT"); p != "" {
		port = p
	}

	cloudDBPath := os.Getenv("GAMEDAY_CLOUD_DB")
	if cloudDBPath == "" {
		cloudDBPath = "gameday_cloud.db"
	}
	d, err := db.New(db.WithPath(cloudDBPath))
	if err != nil {
		slog.Error("Error initializing database", "error", err)
		os.Exit(2)
	}

	w, err := web.NewServer(web.WithDB(d), web.WithScope("cloud"), web.WithTemplateDebug(cloudTemplateDebug), web.EventBus(event.New()))
	if err != nil {
		slog.Error("Error initializing webserver", "error", err)
		os.Exit(2)
	}

	_, modDeps := modules.ResolveModules("cloud", d, w)

	for name, handle := range modDeps {
		slog.Info("Mounting module", "module", name)
		w.Mount(path.Join("/ui/mod", name), handle.Router())
		w.AddNavElement(handle.NavList(path.Join("/ui/mod", name))...)
		w.AddTemplateLoader(handle.TemplateLoader())

		if err := handle.Migrate(); err != nil {
			slog.Error("Error migrating", "module", name, "error", err)
			quit <- syscall.SIGINT
		}
	}

	// Mount the event bus websocket endpoint (open by default, like
	// the public scoreboard data endpoint).
	w.Handle("/ui/events", w.Bus().Handler())

	go func() {
		if err := w.Serve(":" + port); err != nil && err != http.ErrServerClosed {
			slog.Error("Error binding webserver", "error", err)
			quit <- syscall.SIGINT
		}
	}()

	slog.Info("Startup Complete!", "port", port)

	<-quit
	slog.Info("Shutting Down...")

	w.Bus().Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := w.Shutdown(ctx); err != nil {
		slog.Error("Error during shutdown", "error", err)
		os.Exit(2)
	}

	slog.Info("Goodbye!")
}
