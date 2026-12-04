package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/future-props-lab/fpl-core/apphost"
	"github.com/future-props-lab/fpl-core/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/apphost/assets"
	"github.com/future-props-lab/fpl-core/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/apphost/mediatools"
	"github.com/future-props-lab/galgame-workshop/internal/annotation"
	"github.com/future-props-lab/galgame-workshop/internal/exporting"
	"github.com/future-props-lab/galgame-workshop/internal/httpapi"
	"github.com/future-props-lab/galgame-workshop/internal/schema"
	"github.com/future-props-lab/galgame-workshop/internal/storage"
	"github.com/future-props-lab/galgame-workshop/internal/transcription"
	"github.com/future-props-lab/galgame-workshop/internal/video"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
)

func definition() apphost.Definition {
	return apphost.Definition{
		ApplicationID: "dsh-galgame-workshop", Version: "0.6.0-dev", Port: 9363,
		Initialize: func(ctx context.Context, root string) error {
			if err := schema.Initialize(ctx, root); err != nil {
				return err
			}
			return os.Mkdir(filepath.Join(root, "staging"), 0700)
		},
		Open: func(ctx context.Context, runtime apphost.Runtime) (http.Handler, func() error, error) {
			db, err := schema.Open(ctx, runtime.Root, "galgame")
			if err != nil {
				return nil, nil, err
			}
			filesDB, err := schema.Open(ctx, runtime.Root, "assets")
			if err != nil {
				db.Close()
				return nil, nil, err
			}
			renderDB, err := schema.Open(ctx, runtime.Root, "rendering")
			if err != nil {
				filesDB.Close()
				db.Close()
				return nil, nil, err
			}
			cleanup := func() error { return errors.Join(renderDB.Close(), filesDB.Close(), db.Close()) }
			files, err := assets.New(ctx, filesDB, filepath.Join(runtime.Root, "assets"))
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			store, err := storage.New(ctx, db, files)
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			calls, err := dispatch.Attach(ctx, db, "galgame")
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			if err := store.References.RecoverExclusive(ctx); err != nil {
				cleanup()
				return nil, nil, err
			}
			if err := store.References.ResumePending(ctx); err != nil {
				cleanup()
				return nil, nil, err
			}
			if err := files.RecoverGalgameUploadsExclusive(ctx); err != nil {
				cleanup()
				return nil, nil, err
			}
			if err := store.RecoverUploadsExclusive(ctx); err != nil {
				cleanup()
				return nil, nil, err
			}
			if err := store.RecoverSnapshotsExclusive(ctx); err != nil {
				cleanup()
				return nil, nil, err
			}
			jobs, err := video.NewJobs(renderDB, filepath.Join(runtime.Root, "rendering"))
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			if err := jobs.RecoverExclusive(ctx); err != nil {
				cleanup()
				return nil, nil, err
			}
			staging := filepath.Join(runtime.Root, "staging")
			if err := httpapi.RecoverInputSpoolsExclusive(staging); err != nil {
				cleanup()
				return nil, nil, err
			}
			workers, cancel := context.WithCancel(context.Background())
			var group sync.WaitGroup
			group.Go(func() { store.References.Run(workers) })
			group.Go(func() { files.RunCleanup(workers) })
			group.Go(func() { store.RunUploads(workers) })
			group.Go(func() { store.RunSnapshots(workers) })
			asr := transcription.Runner{Business: store, Dispatch: calls, Core: runtime.Core}
			group.Go(func() { asr.Run(workers) })
			closeApplication := func() error { cancel(); group.Wait(); return cleanup() }
			mux := http.NewServeMux()
			tools := mediatools.Discover()
			renderer := video.NewRenderer(os.Getenv("FPL_GALGAME_ENGINE_PYTHON"), os.Getenv("FPL_GALGAME_ENGINE_SCRIPT"), staging, tools.FFmpeg, tools.FFprobe)
			exports := exporting.Runner{Business: store, Jobs: jobs, Renderer: renderer, Authority: runtime.Core, Tools: tools}
			group.Go(func() { exports.Run(workers) })
			(httpapi.Projects{Store: store, Staging: staging, Tools: tools, Models: runtime.Core, Renderer: renderer, Reveal: mediatools.RevealFolder, Annotation: &annotation.Client{Core: runtime.Core}}).Install(mux)
			(assetapi.Library{Store: files}).Install(mux)
			(assetapi.Content{Store: files}).Install(mux)
			return mux, closeApplication, nil
		},
	}
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := apphost.Run(ctx, os.Args[1:], definition()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
