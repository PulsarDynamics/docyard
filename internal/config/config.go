package config

import (
	"os"
	"strconv"
)

type Config struct {
	Port                string
	BaseURL             string
	DatabaseURL         string
	AdminDatabaseURL    string
	DataDir             string
	BuilderBin          string
	CookieSecure        bool
	DevMode             bool
	BuildTimeoutSeconds int
	// HubSSOSecret turns on sign-in through the Pulsar Hub (POST /v1/auth/hub).
	HubSSOSecret string
	// HubOrgSlug is the organization new Hub users join; empty means the only one.
	HubOrgSlug string
}

func Load() Config {
	timeout := 60
	if raw := os.Getenv("DOCYARD_BUILD_TIMEOUT_SECONDS"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			timeout = n
		}
	}
	return Config{
		Port:                getEnv("DOCYARD_PORT", "8090"),
		BaseURL:             getEnv("DOCYARD_BASE_URL", "http://localhost:8090"),
		DatabaseURL:         getEnv("DOCYARD_DATABASE_URL", "postgres://docyard_app:docyard_app@localhost:5432/docyard?sslmode=disable"),
		AdminDatabaseURL:    getEnv("DOCYARD_ADMIN_DATABASE_URL", "postgres://berkormanli@localhost:5432/docyard?sslmode=disable"),
		DataDir:             getEnv("DOCYARD_DATA_DIR", "./data"),
		BuilderBin:          getEnv("DOCYARD_BUILDER_BIN", "./bin/docyard-builder"),
		CookieSecure:        os.Getenv("DOCYARD_COOKIE_SECURE") == "true",
		DevMode:             getEnv("DOCYARD_DEV_MODE", "true") == "true",
		BuildTimeoutSeconds: timeout,
		HubSSOSecret:        os.Getenv("DOCYARD_HUB_SSO_SECRET"),
		HubOrgSlug:          os.Getenv("DOCYARD_HUB_ORG_SLUG"),
	}
}

func getEnv(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
