package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pulsarsoftwares/docyard/internal/builder"
	"github.com/pulsarsoftwares/docyard/internal/config"
	"github.com/pulsarsoftwares/docyard/internal/db"
	"github.com/pulsarsoftwares/docyard/internal/gitrepo"
	"github.com/pulsarsoftwares/docyard/internal/httpapi"
	"github.com/pulsarsoftwares/docyard/internal/jobs"
	"github.com/pulsarsoftwares/docyard/internal/seed"
	"github.com/pulsarsoftwares/docyard/internal/storage"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "migrate":
		if err := db.Migrate(ctx, cfg.AdminDatabaseURL); err != nil {
			log.Fatalf("migrate failed: %v", err)
		}
		log.Println("migrations applied cleanly")

	case "seed":
		pool, err := db.Connect(ctx, cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("connect db: %v", err)
		}
		defer pool.Close()

		gitMgr, store, runner := mustInfra(cfg)
		worker := jobs.NewWorker(pool, cfg, gitMgr, store, runner)
		if err := seed.Run(ctx, pool, cfg, gitMgr, worker); err != nil {
			log.Fatalf("seed failed: %v", err)
		}
		log.Println("seed completed cleanly")

	case "worker":
		pool, err := db.Connect(ctx, cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("connect db: %v", err)
		}
		defer pool.Close()

		gitMgr, store, runner := mustInfra(cfg)
		worker := jobs.NewWorker(pool, cfg, gitMgr, store, runner)
		log.Println("docyard worker started")
		worker.Run(ctx)

	case "serve":
		pool, err := db.Connect(ctx, cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("connect db: %v", err)
		}
		defer pool.Close()

		gitMgr, store, runner := mustInfra(cfg)
		worker := jobs.NewWorker(pool, cfg, gitMgr, store, runner)
		go worker.Run(ctx)

		router := httpapi.NewRouter(pool, cfg, gitMgr, store, runner)
		srv := &http.Server{
			Addr:              ":" + cfg.Port,
			Handler:           router,
			ReadHeaderTimeout: 10 * time.Second,
		}

		go func() {
			log.Printf("docyard listening on http://localhost:%s", cfg.Port)
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("server error: %v", err)
			}
		}()

		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)

	default:
		log.Fatalf("unknown command %q (expected migrate, seed, serve, or worker)", cmd)
	}
}

func mustInfra(cfg config.Config) (*gitrepo.Manager, *storage.ArtifactStore, *builder.Runner) {
	gitMgr, err := gitrepo.NewManager(cfg.DataDir)
	if err != nil {
		log.Fatalf("init git manager: %v", err)
	}
	store, err := storage.NewArtifactStore(cfg.DataDir)
	if err != nil {
		log.Fatalf("init artifact store: %v", err)
	}
	runner := builder.NewRunner(cfg.BuilderBin, cfg.BuildTimeoutSeconds)
	return gitMgr, store, runner
}
