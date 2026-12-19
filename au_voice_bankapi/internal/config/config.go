package config

import (
	"os"
	"time"
)

// Config holds server configuration loaded from environment variables with defaults.
type Config struct {
	Port            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
}

// Load returns the application configuration.
func Load() Config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3020"
	}

	return Config{
		Port:            port,
		ReadTimeout:     10 * time.Second,
		WriteTimeout:    15 * time.Second,
		IdleTimeout:     60 * time.Second,
		ShutdownTimeout: 10 * time.Second,
	}
}
