package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"relais/bot"
	"relais/config"
	"relais/proxy"
	"relais/torbox"
	"relais/version"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

func openDatabase(databaseURL string) (*sql.DB, error) {
	lower := strings.ToLower(strings.TrimSpace(databaseURL))
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		db, err := sql.Open("pgx", databaseURL)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(25)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(15 * time.Minute)
		return db, nil
	}

	dbPath := strings.TrimPrefix(databaseURL, "sqlite://")
	dbPath = strings.TrimPrefix(dbPath, "file:")
	if dbPath == "" {
		dbPath = "data/relais.db"
	}

	if dbPath != ":memory:" {
		if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, err
			}
		}
	}

	dsn := dbPath
	if !strings.Contains(dsn, "?") {
		dsn += "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	return db, nil
}

func main() {
	isMCPMode := false
	for _, arg := range os.Args[1:] {
		if arg == "--version" || arg == "-v" || arg == "version" {
			fmt.Printf("relais %s\n", version.Version)
			return
		}
		if arg == "mcp" || arg == "--mcp" {
			isMCPMode = true
			break
		}
	}

	if isMCPMode {
		// In stdio MCP mode, logs must go to stderr so stdout is reserved for JSON-RPC
		log.SetOutput(os.Stderr)
		log.Printf("Starting relais %s in Native MCP Server mode (stdio)...", version.Version)
	} else {
		log.Printf("Starting relais %s (TorBox Relay, Media Hub & Proxy)...", version.Version)
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	torboxClientPool, err := torbox.NewClientPool([]string{})
	if err != nil {
		log.Fatalf("Failed to initialize TorBox client pool: %v", err)
	}

	db, err := openDatabase(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	proxyServer, err := proxy.NewServer(cfg, torboxClientPool, db)
	if err != nil {
		log.Fatalf("Failed to initialize relay server: %v", err)
	}

	if isMCPMode {
		defaultUser := os.Getenv("RELAIS_USER_ID")
		if err := proxyServer.ServeMCPStdio(defaultUser); err != nil {
			log.Fatalf("MCP server error: %v", err)
		}
		return
	}

	go func() {
		if err := proxyServer.Start(); err != nil {
			log.Fatalf("Failed to start relay server: %v", err)
		}
	}()

	discordBot, err := bot.NewBot(cfg.DiscordBotToken, torboxClientPool, proxyServer)
	if err != nil {
		log.Fatalf("Failed to initialize Discord bot: %v", err)
	}

	if err := discordBot.Start(); err != nil {
		log.Fatalf("Failed to start Discord bot: %v", err)
	}

	log.Println("relais is running. Press CTRL+C to exit.")

	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-sc

	log.Println("Shutting down relais...")
	discordBot.Stop()
	proxyServer.Stop()
	log.Println("relais has been shut down gracefully.")
}
