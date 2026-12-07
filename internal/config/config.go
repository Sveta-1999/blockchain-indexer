package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

// Config holds all settings for the application.
type Config struct {
	RPCURL       string
	DatabaseURL  string
	FetchWorkers int
	RPCRPS       int
	HTTPAddr     string
}

// Load reads settings from environment variables and checks them.
// It returns ALL problems at once, not only the first one.
func Load() (Config, error) {
	var cfg Config
	var errs []error

	cfg.RPCURL = os.Getenv("RPC_URL")
	if cfg.RPCURL == "" {
		errs = append(errs, errors.New("RPC_URL is required"))
	}

	cfg.DatabaseURL = os.Getenv("DATABASE_URL")
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	rps, err := intFromEnv("RPC_RPS", 20)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.RPCRPS = rps

	n, err := intFromEnv("FETCH_WORKERS", 4)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.FetchWorkers = n

	cfg.HTTPAddr = os.Getenv("HTTP_ADDR")
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = ":8081"
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid config: %w", errors.Join(errs...))
	}
	return cfg, nil
}

func intFromEnv(key string, def int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be a number, got %q", key, raw)
	}
	if n < 1 {
		return 0, fmt.Errorf("%s must be at least 1, got %d", key, n)
	}
	return n, nil
}
