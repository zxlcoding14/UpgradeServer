// Package config loads service configuration from environment variables.
package config

import (
	"errors"
	"os"
	"strings"
)

// Config holds all runtime settings. Everything is read from the environment
// so the same binary runs locally, in Docker, or in a platform orchestrator.
type Config struct {
	// ListenAddr is the HTTP bind address, e.g. ":8080".
	ListenAddr string
	// Store is "postgres" (default) or "memory" (local smoke / tests).
	Store string
	// DatabaseURL is a pgx connection string; required when Store=="postgres".
	DatabaseURL string
	// AdminToken, when non-empty, protects /api/v1/stats/* via Bearer auth.
	AdminToken string
	// KeyFile is a PEM P-256 private key for manifest signing. Empty disables
	// signing (manifests are still served, unsigned).
	KeyFile string
	// KeyID identifies the signing key to clients (X-Upgrade-Key-Id header).
	KeyID string
}

func Load() (Config, error) {
	c := Config{
		ListenAddr:  getenv("LISTEN_ADDR", ":8080"),
		Store:       strings.ToLower(getenv("STORE", "postgres")),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		AdminToken:  os.Getenv("ADMIN_TOKEN"),
		KeyFile:     os.Getenv("ECDSA_KEY_FILE"),
		KeyID:       getenv("ECDSA_KEY_ID", "upgrade-signing-2026"),
	}
	if c.Store == "postgres" && c.DatabaseURL == "" {
		return c, errors.New("DATABASE_URL is required when STORE=postgres")
	}
	return c, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
