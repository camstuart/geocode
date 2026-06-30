package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
)

// Config holds the runtime configuration, all sourced from the environment so
// the same binary works locally and in Docker without code changes.
type Config struct {
	Port             string
	NominatimURL     string
	ElevationURL     string
	NominatimTimeout time.Duration
	ElevationTimeout time.Duration
}

func loadConfig() Config {
	return Config{
		Port:         env("PORT", "9900"),
		NominatimURL: env("NOMINATIM_URL", "http://localhost:9080"),
		ElevationURL: env("ELEVATION_URL", "http://localhost:9000"),
		// Nominatim is a fast local DB lookup. The elevation service may have to
		// fetch a cold SRTM tile from S3 on first hit, so it gets far more headroom.
		NominatimTimeout: envDuration("NOMINATIM_TIMEOUT", 10*time.Second),
		ElevationTimeout: envDuration("ELEVATION_TIMEOUT", 60*time.Second),
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// envDuration reads a Go duration string (e.g. "60s", "2m") from the
// environment, falling back to a default if unset or unparseable.
func envDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		log.Printf("warning: invalid %s=%q, using default %s", key, v, fallback)
	}
	return fallback
}

func main() {
	cfg := loadConfig()

	// No global client timeout — each upstream call sets its own deadline via
	// context (see below), so a slow elevation fetch can't be cut off by the
	// same short limit that's right for Nominatim.
	client := &http.Client{}
	svc := &Service{
		client:           client,
		nominatimURL:     cfg.NominatimURL,
		elevationURL:     cfg.ElevationURL,
		nominatimTimeout: cfg.NominatimTimeout,
		elevationTimeout: cfg.ElevationTimeout,
	}

	r := gin.Default()
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	r.GET("/geocode", svc.handleGeocode)

	log.Printf("listening on :%s (nominatim=%s elevation=%s)",
		cfg.Port, cfg.NominatimURL, cfg.ElevationURL)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
