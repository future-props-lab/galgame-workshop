package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediarender"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/workshop"
	"github.com/future-props-lab/fpl-core/packages/go/embedded"
	"github.com/future-props-lab/galgame-workshop/internal/annotation"
	"github.com/future-props-lab/galgame-workshop/internal/exporting"
	"github.com/future-props-lab/galgame-workshop/internal/httpapi"
	"github.com/future-props-lab/galgame-workshop/internal/schema"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"github.com/future-props-lab/galgame-workshop/internal/transcription"
	"github.com/future-props-lab/galgame-workshop/internal/video"
)

func definition() apphost.Definition {
	return apphost.Definition{
		ApplicationID: "dsh-galgame-workshop", Version: "0.6.0-dev", Port: 9365,
		DisplayName: "Galgame 工坊", HomePath: "/apps/galgame-workshop", Editors: true, Embedded: embedded.Provider{}, Upgrade: schema.Upgrade,
		Initialize: func(ctx context.Context, root string) error {
			if err := schema.Initialize(ctx, root); err != nil {
				return err
			}
			return os.Mkdir(filepath.Join(root, "staging"), 0700)
		},
		Open: openWorkshop,
	}
}

func openWorkshop(ctx context.Context, runtime apphost.Runtime) (http.Handler, func() error, error) {
	return workshop.Open(ctx, runtime, "galgame", schema.Open, func(w *workshop.Services) (http.Handler, error) {
		db, filesDB, renderDB := w.Business, w.Assets, w.Rendering
		files, err := assets.New(ctx, filesDB, filepath.Join(runtime.Root, "assets"))
		if err != nil {
			return nil, err
		}
		store, err := storage.New(ctx, db, files)
		if err != nil {
			return nil, err
		}
		calls, err := dispatch.Attach(ctx, db, "galgame")
		if err != nil {
			return nil, err
		}
		if err := store.References.RecoverBeforeServing(ctx); err != nil {
			return nil, err
		}
		if err := store.RecoverUploadsExclusive(ctx); err != nil {
			return nil, err
		}
		if err := store.RecoverSnapshotsExclusive(ctx); err != nil {
			return nil, err
		}
		jobs, err := video.NewJobs(renderDB, filepath.Join(runtime.Root, "rendering"))
		if err != nil {
			return nil, err
		}
		if err := jobs.RecoverExclusive(ctx); err != nil {
			return nil, err
		}
		staging := filepath.Join(runtime.Root, "staging")
		if err := httpapi.RecoverInputSpoolsExclusive(staging); err != nil {
			return nil, err
		}
		asr := transcription.Runner{Business: store, Dispatch: calls, Core: runtime.Core}
		runtime.Editors.Configure(httpapi.EditorFlush, (storage.StopChecks{Business: db, Files: filesDB, Rendering: renderDB, References: store.References, Dispatch: calls}).Blockers)
		mux := http.NewServeMux()
		(apphost.ProjectFileBrowser{Projects: store.FileProjects}).Install(mux)
		tools := mediatools.Discover()
		renderer := video.NewRenderer(os.Getenv("FPL_GALGAME_ENGINE_PYTHON"), os.Getenv("FPL_GALGAME_ENGINE_SCRIPT"), staging, tools.FFmpeg, tools.FFprobe)
		exports := exporting.Runner{Business: store, Jobs: jobs, Renderer: renderer, Authority: runtime.Core, Tools: tools}
		w.AddWorkers(store.References.Run, files.RunCleanup, store.RunUploads, store.RunSnapshots, asr.Run, exports.Run)
		(httpapi.Projects{Store: store, Staging: staging, Tools: tools, Models: runtime.Core, Renderer: renderer, Reveal: mediatools.RevealFolder, Annotation: &annotation.Client{Core: runtime.Core}}).Install(mux)
		(assetapi.Library{Store: files}).Install(mux)
		(assetapi.Content{Store: files, Renderer: mediarender.FromEnvironment(os.Getenv)}).Install(mux)
		if err := httpapi.InstallAssistantOperations(mux, runtime.Peers); err != nil {
			return nil, err
		}
		return mux, nil
	})
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := apphost.Run(ctx, os.Args[1:], definition()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
