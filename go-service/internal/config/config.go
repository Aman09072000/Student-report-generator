// Package config loads and exposes application configuration from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

// Config holds all configuration values for the Go service.
type Config struct {
	// Port on which this Go service listens.
	Port int

	// BackendBaseURL is the base URL of the Node.js backend API (e.g. http://localhost:5007).
	BackendBaseURL string

	// BackendAdminEmail and BackendAdminPassword are the credentials used
	// by the Go service to authenticate against the Node.js API.
	BackendAdminEmail    string
	BackendAdminPassword string
}

// Load reads configuration from a .env file (if present) and then from environment variables.
// Environment variables always take precedence over values defined in the .env file.
func Load() (*Config, error) {
	// Attempt to load .env – ignore error when the file does not exist so that
	// production deployments that inject variables directly are still supported.
	_ = godotenv.Load()

	port, err := strconv.Atoi(getEnvOrDefault("GO_SERVICE_PORT", "8080"))
	if err != nil {
		return nil, fmt.Errorf("invalid GO_SERVICE_PORT: %w", err)
	}

	cfg := &Config{
		Port:                 port,
		BackendBaseURL:       getEnvOrDefault("BACKEND_BASE_URL", "http://localhost:5007"),
		BackendAdminEmail:    getEnvOrDefault("BACKEND_ADMIN_EMAIL", "admin@school-admin.com"),
		BackendAdminPassword: getEnvOrDefault("BACKEND_ADMIN_PASSWORD", "3OU4zn3q6Zh9"),
	}

	return cfg, nil
}

func getEnvOrDefault(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}

