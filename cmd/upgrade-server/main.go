// Command upgrade-server is the upgrade-check backend: manifest lookup,
// install reports, statistics, and health probes, backed by PostgreSQL.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/zxlcoding14/upgradeserver/internal/config"
	"github.com/zxlcoding14/upgradeserver/internal/filestore"
	"github.com/zxlcoding14/upgradeserver/internal/httpapi"
	"github.com/zxlcoding14/upgradeserver/internal/pii"
	"github.com/zxlcoding14/upgradeserver/internal/store"
	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var st store.Store
	if cfg.Store == "memory" {
		log.Warn("using in-memory store (ephemeral; for local smoke only)")
		mem := store.NewMemory()
		if seed := os.Getenv("SEED_RELEASES"); seed != "" {
			if err := seedMemory(mem, seed); err != nil {
				log.Error("seed releases", "path", seed, "err", err)
				os.Exit(2)
			}
			log.Info("seeded in-memory releases", "path", seed)
		}
		st = mem
	} else {
		poolCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		st, err = store.OpenPostgres(poolCtx, cfg.DatabaseURL)
		cancel()
		if err != nil {
			log.Error("open postgres", "err", err)
			os.Exit(1)
		}
	}
	defer st.Close()

	// Manifest signing is mandatory: fail closed rather than serve unsigned.
	var signer *upgrade.Signer
	if cfg.KeyFile == "" {
		log.Error("ECDSA_KEY_FILE is required (manifest signing is mandatory)")
		os.Exit(2)
	}
	pemBytes, err := os.ReadFile(cfg.KeyFile)
	if err != nil {
		log.Error("read key file", "path", cfg.KeyFile, "err", err)
		os.Exit(1)
	}
	signer, err = upgrade.NewSigner(pemBytes, cfg.KeyID)
	if err != nil {
		log.Error("load signing key", "err", err)
		os.Exit(1)
	}
	x, y := signer.PublicHex()
	log.Info("manifest signing enabled", "key_id", signer.KeyID(), "pubkey_x", x, "pubkey_y", y)

	// Feedback attachments (disk backend) and contact-field encryption.
	var files filestore.Store
	if cfg.FeedbackStorageDir != "" {
		files = filestore.NewDisk(cfg.FeedbackStorageDir)
	}
	piiCipher, err := pii.New(cfg.PIIKey)
	if err != nil {
		log.Error("init pii cipher", "err", err)
		os.Exit(1)
	}
	if piiCipher != nil && piiCipher.Enabled() {
		log.Info("feedback PII encryption enabled")
	} else {
		log.Warn("feedback PII encryption disabled (PII_KEY not set)")
	}

	handler := httpapi.NewWithOptions(st, signer, cfg.AdminToken, log, httpapi.Options{
		Files:   files,
		PII:     piiCipher,
		MaxBody: cfg.FeedbackMaxBody,
		MaxFile: cfg.FeedbackMaxFile,
	})

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.ListenAddr, "store", cfg.Store)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		log.Info("shutdown signal received")
		shCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shCtx); err != nil {
			log.Error("graceful shutdown", "err", err)
		}
	}
}

// seedMemory loads a JSON array of releases into the memory store, for local
// smoke testing without a PostgreSQL instance.
func seedMemory(m *store.Memory, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var rels []upgrade.Release
	if err := json.Unmarshal(b, &rels); err != nil {
		return err
	}
	m.Seed(rels...)
	return nil
}
