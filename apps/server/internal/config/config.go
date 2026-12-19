package config

import (
	"net/url"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
)

type Config struct {
	Port                 string
	DatabaseURL          string
	MediaDir             string
	PublicBaseURL        string
	SessionSecret        string
	WebDistDir           string
	GeminiAPIKey         string
	GeminiModel          string
	GeminiEmbeddingModel string
	TelegramBotToken     string
}

func Load() Config {
	// Load .env from repo root or current dir if present (ignore if missing in prod).
	_ = godotenv.Load(".env")
	_ = godotenv.Load("../../.env")

	mediaDir := getEnv("MEDIA_DIR", "./data/media")
	if abs, err := filepath.Abs(mediaDir); err == nil {
		mediaDir = abs
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		if pgHost := os.Getenv("PGHOST"); pgHost != "" {
			u := &url.URL{
				Scheme:   "postgres",
				User:     url.UserPassword(getEnv("PGUSER", "sharedpool"), os.Getenv("PGPASSWORD")),
				Host:     pgHost + ":" + getEnv("PGPORT", "5432"),
				Path:     "/" + getEnv("PGDATABASE", "sharedpool"),
				RawQuery: "sslmode=" + getEnv("PGSSLMODE", "disable"),
			}
			dbURL = u.String()
		} else {
			dbURL = "postgres://sharedpool:sharedpool@127.0.0.1:5432/sharedpool?sslmode=disable"
		}
	}

	return Config{
		Port:                 getEnv("PORT", "8080"),
		DatabaseURL:          dbURL,
		MediaDir:             mediaDir,
		PublicBaseURL:        getEnv("PUBLIC_BASE_URL", "http://localhost:5173"),
		SessionSecret:        getEnv("SESSION_SECRET", "dev-secret-change-in-production"),
		WebDistDir:           getEnv("WEB_DIST_DIR", ""),
		GeminiAPIKey:         os.Getenv("GEMINI_API_KEY"),
		GeminiModel:          getEnv("GEMINI_MODEL", "gemini-flash-lite-latest"),
		GeminiEmbeddingModel: getEnv("GEMINI_EMBEDDING_MODEL", "gemini-embedding-2"),
		TelegramBotToken:     os.Getenv("TELEGRAM_BOT_TOKEN"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
