package config

import (
	"log"
	"os"
	"slices"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	DiscordBotToken     string
	DiscordClientID     string
	DiscordClientSecret string
	AdminUsers          []string
	ProxyBaseURL        string
	ProxyPort           string
	AdminAPIEnabled     bool
	ProxyMode           bool
	DatabaseURL         string
	EncryptionKey       string
}

func getEnvWithFallback(primary, fallback string) string {
	if val := strings.TrimSpace(os.Getenv(primary)); val != "" {
		return val
	}
	if fallback != "" {
		if val := strings.TrimSpace(os.Getenv(fallback)); val != "" {
			log.Printf("[config] Notice: using fallback env %s (prefer %s)", fallback, primary)
			return val
		}
	}
	return ""
}

func LoadConfig() (*Config, error) {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, using environment variables")
	}

	port := getEnvWithFallback("RELAIS_PORT", "PROXY_PORT")
	if port == "" {
		port = "8080"
	}

	baseURL := getEnvWithFallback("RELAIS_BASE_URL", "PROXY_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:" + port
	}

	databaseURL := getEnvWithFallback("RELAIS_DATABASE_URL", "DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "data/relais.db"
	}

	adminAPI := getEnvWithFallback("RELAIS_ADMIN_API_ENABLED", "ADMIN_API_ENABLED")
	proxyMode := getEnvWithFallback("RELAIS_PROXY_MODE", "PROXY_MODE")

	cfg := &Config{
		DiscordBotToken:     getEnvWithFallback("RELAIS_BOT_TOKEN", "DISCORD_BOT_TOKEN"),
		DiscordClientID:     getEnvWithFallback("RELAIS_DISCORD_CLIENT_ID", "DISCORD_CLIENT_ID"),
		DiscordClientSecret: getEnvWithFallback("RELAIS_DISCORD_CLIENT_SECRET", "DISCORD_CLIENT_SECRET"),
		AdminUsers:          parseEnvList("RELAIS_ADMIN_USERS", "ADMIN_USERS"),
		ProxyBaseURL:        baseURL,
		ProxyPort:           port,
		AdminAPIEnabled:     strings.ToLower(adminAPI) != "false",
		ProxyMode:           strings.ToLower(proxyMode) != "false",
		DatabaseURL:         databaseURL,
		EncryptionKey:       getEnvWithFallback("RELAIS_ENCRYPTION_KEY", "ENCRYPTION_KEY"),
	}

	if cfg.DiscordBotToken == "" {
		log.Fatal("RELAIS_BOT_TOKEN (or DISCORD_BOT_TOKEN) is not set")
	}

	if cfg.EncryptionKey == "" {
		log.Println("[config] WARNING: RELAIS_ENCRYPTION_KEY is not set; encryption at rest for FTP/cloud credentials is disabled")
	} else if len(cfg.EncryptionKey) != 32 {
		log.Fatalf("RELAIS_ENCRYPTION_KEY (or ENCRYPTION_KEY) must be exactly 32 bytes (got %d)", len(cfg.EncryptionKey))
	}

	log.Printf("relais HTTP server listening on port %s", cfg.ProxyPort)
	log.Printf("relais base URL: %s", cfg.ProxyBaseURL)
	log.Printf("relais database: %s", cfg.DatabaseURL)
	if cfg.DiscordClientID != "" && cfg.DiscordClientSecret != "" {
		log.Println("Web Dashboard enabled (Discord OAuth2 configured)")
	} else {
		log.Println("Web Dashboard disabled (set RELAIS_DISCORD_CLIENT_ID and RELAIS_DISCORD_CLIENT_SECRET to enable)")
	}

	return cfg, nil
}

func parseEnvList(primary, fallback string) []string {
	var items []string
	envVal := getEnvWithFallback(primary, fallback)
	if envVal == "" {
		return items
	}

	envVal = strings.Trim(envVal, "[]")
	rawItems := strings.Split(envVal, ",")

	for _, item := range rawItems {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" && !slices.Contains(items, trimmed) {
			items = append(items, trimmed)
		}
	}
	return items
}
