package proxy

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"relais/config"
	"relais/torbox"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// GetDownloadManager returns the server's download manager instance
func (s *Server) GetDownloadManager() *DownloadManager {
	return s.downloadManager
}

//go:embed dist/*
var distFS embed.FS

var (
	viewerTemplate    = template.Must(template.ParseFS(distFS, "dist/viewer/index.html"))
	browserTemplate   = template.Must(template.ParseFS(distFS, "dist/browser/index.html"))
	readerTemplate    = template.Must(template.ParseFS(distFS, "dist/reader/index.html"))
	dashboardTemplate = template.Must(template.ParseFS(distFS, "dist/dashboard/index.html"))
	previewTemplate   = template.Must(template.ParseFS(distFS, "dist/preview/index.html"))
	hostersTemplate   = template.Must(template.ParseFS(distFS, "dist/hosters/index.html"))

	scalarBytes, _          = distFS.ReadFile("dist/scalar/index.html")
	openapiBytes, _         = distFS.ReadFile("dist/openapi.yaml")
	faviconBytes, _         = distFS.ReadFile("dist/favicon.ico")
	iconTransparentBytes, _ = distFS.ReadFile("dist/icon_transparent.png")
	logoSVGBytes, _         = distFS.ReadFile("dist/logo.svg")
)

type DownloadEntry struct {
	Type        string // "torrent" or "webdl"
	ID          int
	ClientIndex int
}

// Server is a thin routing and lifecycle struct.
// Business logic lives behind seams: Store (DB), DownloadManager (queue), adapters (torbox).
type Server struct {
	baseURL             string
	port                string
	clientPool          *torbox.ClientPool
	downloads           map[string]*DownloadEntry
	mu                  sync.RWMutex
	httpServer          *http.Server
	store               *Store
	discordClientID     string
	discordClientSecret string
	discordBotToken     string
	adminUsers          []string
	adminAPIEnabled     bool
	proxyMode           bool

	apiRateLimits   map[string]time.Time
	apiRateLimitsMu sync.Mutex

	downloadManager *DownloadManager
	ftpManager      *FTPManager
}

// sharedDownloadHTTPClient bounds connection setup and response headers without capping
// total transfer duration so large streaming downloads are never interrupted.
var sharedDownloadHTTPClient = &http.Client{
	Transport: &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   16,
	},
}

func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		h.Set("Content-Security-Policy", "frame-ancestors 'self'; base-uri 'self'; form-action 'self'")
		if strings.HasPrefix(strings.ToLower(s.baseURL), "https://") || r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// NewServer accepts a Config struct, a ClientPool, and an open database connection.
// The constructor reads what it needs from config; callers don't thread individual values.
func NewServer(cfg *config.Config, clientPool *torbox.ClientPool, db *sql.DB) (*Server, error) {
	st := NewStore(db, cfg.EncryptionKey)

	if err := st.CreateTables(); err != nil {
		return nil, fmt.Errorf("failed to create tables: %w", err)
	}

	s := &Server{
		baseURL:             strings.TrimRight(cfg.ProxyBaseURL, "/"),
		port:                cfg.ProxyPort,
		clientPool:          clientPool,
		downloads:           make(map[string]*DownloadEntry),
		store:               st,
		discordClientID:     cfg.DiscordClientID,
		discordClientSecret: cfg.DiscordClientSecret,
		discordBotToken:     cfg.DiscordBotToken,
		adminUsers:          cfg.AdminUsers,
		adminAPIEnabled:     cfg.AdminAPIEnabled,
		proxyMode:           cfg.ProxyMode,
		apiRateLimits:       make(map[string]time.Time),
	}

	// Initialize default settings, syncing DB keys to client pool
	st.InitDefaultSettings(clientPool.GetKeys())
	if storedKeys := st.GetStoredKeys(); len(storedKeys) > 0 {
		clientPool.UpdateKeys(storedKeys)
	}

	// Initialize Managers
	s.downloadManager = NewDownloadManager(s)
	s.ftpManager = NewFTPManager(s)

	// Load existing links from database into memory
	downloads, err := st.LoadDownloadLinks()
	if err != nil {
		return nil, fmt.Errorf("failed to load existing links from database: %w", err)
	}
	s.downloads = downloads
	log.Printf("Loaded %d proxy links from database", len(downloads))

	mux := http.NewServeMux()
	s.registerRoutes(mux)

	s.httpServer = &http.Server{
		Addr:              ":" + s.port,
		Handler:           s.securityHeadersMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	return s, nil
}

func (s *Server) registerRoutes(mux *http.ServeMux) {
	// Static assets from Vite build
	if assetsFS, err := fs.Sub(distFS, "dist/assets"); err == nil {
		mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(assetsFS))))
	}

	// Static / content routes
	mux.HandleFunc("/dl/", s.handleDownload)
	mux.HandleFunc("/view/", s.handleView)
	mux.HandleFunc("/browse/", s.handleBrowse)
	mux.HandleFunc("/read/", s.handleRead)
	mux.HandleFunc("/og-image", s.handleOgImage)
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/x-icon")
		w.Write(faviconBytes)
	})
	mux.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(iconTransparentBytes)
	})
	mux.HandleFunc("/logo.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		w.Write(logoSVGBytes)
	})
	mux.HandleFunc("/v1/docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(scalarBytes)
	})
	mux.HandleFunc("/api/v1/docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(scalarBytes)
	})
	mux.HandleFunc("/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Write(openapiBytes)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/dashboard", http.StatusTemporaryRedirect)
			return
		}
		http.NotFound(w, r)
	})

	if s.discordClientID != "" && s.discordClientSecret != "" {
		// Dashboard UI routes
		mux.HandleFunc("/dashboard", s.handleDashboard)
		mux.HandleFunc("/login", s.handleDashboard)
		mux.HandleFunc("/hosters", s.handleHostersPage)
		mux.HandleFunc("/auth/login", s.handleAuthLogin)
		mux.HandleFunc("/auth/callback", s.handleAuthCallback)
		mux.HandleFunc("/auth/logout", s.handleAuthLogout)
		mux.HandleFunc("/api/v1/auth/login", s.handleAuthLogin)
		mux.HandleFunc("/api/v1/auth/callback", s.handleAuthCallback)
		mux.HandleFunc("/api/v1/auth/logout", s.handleAuthLogout)
	}

	// ─── Canonical /api/v1/* REST Endpoints ───
	mux.HandleFunc("/api/v1/auth/me", s.handleMe)
	mux.HandleFunc("/api/v1/transfers", s.handleHistory)
	mux.HandleFunc("/api/v1/transfers/progress", s.handleProgress)
	mux.HandleFunc("/api/v1/transfers/torrent", s.handleAddTorrent)
	mux.HandleFunc("/api/v1/transfers/torrent-file", s.handleAddTorrentFile)
	mux.HandleFunc("/api/v1/transfers/webdl", s.handleAddWebdl)
	mux.HandleFunc("/api/v1/transfers/remove", s.handleRemoveDownload)
	mux.HandleFunc("/api/v1/transfers/remove-batch", s.handleRemoveDownloads)
	mux.HandleFunc("/api/v1/transfers/rename", s.handleRenameDownload)
	mux.HandleFunc("/api/v1/transfers/regenerate", s.handleRegenerate)
	mux.HandleFunc("/api/v1/transfers/magnet-to-file", s.handleMagnetToFile)
	mux.HandleFunc("/api/v1/transfers/export-data", s.handleExportData)

	mux.HandleFunc("/api/v1/relay/status", s.handleRelayStatus)
	mux.HandleFunc("/api/v1/relay/speedtest", s.handleSpeedtest)
	mux.HandleFunc("/api/v1/relay/hosters", s.handleHosters)
	mux.HandleFunc("/api/v1/relay/queue-status", s.handleQueueStatus)
	mux.HandleFunc("GET /api/v1/relay/queue", s.handleQueueItems)
	mux.HandleFunc("DELETE /api/v1/relay/queue/{id}", s.handleQueueRemove)
	mux.HandleFunc("PATCH /api/v1/relay/queue/{id}/position", s.handleQueueMove)
	mux.HandleFunc("/api/v1/relay/ftp/send", s.handleFtpSend)
	mux.HandleFunc("/api/v1/relay/integration/", s.handleIntegration)

	mux.HandleFunc("/api/v1/search", s.handleSearch)
	mux.HandleFunc("/api/v1/search/tmdb", s.handleTMDBSearch)
	mux.HandleFunc("/api/v1/search/anilist", s.handleAniListSearch)
	mux.HandleFunc("/api/v1/search/games", s.handleSearchGames)
	mux.HandleFunc("/api/v1/search/games/downloads", s.handleGameDownloads)
	mux.HandleFunc("/api/v1/tokens", s.handleTokens)
	mux.HandleFunc("/api/v1/tokens/revoke", s.handleTokenRevoke)
	mux.HandleFunc("/api/v1/user/profile", s.handleUserProfile)
	mux.HandleFunc("/api/v1/user/ftp", s.handleUserFtp)
	mux.HandleFunc("/api/v1/user/cloud", s.handleUserCloud)
	mux.HandleFunc("/api/v1/announcements", s.handleAnnouncementsGet)

	mux.HandleFunc("/api/v1/admin/history", s.handleAdminHistory)
	mux.HandleFunc("/api/v1/admin/access", s.handleAdminAccessGet)
	mux.HandleFunc("/api/v1/admin/access/toggle", s.handleAdminAccessToggle)
	mux.HandleFunc("/api/v1/admin/access/add", s.handleAdminAccessAdd)
	mux.HandleFunc("/api/v1/admin/access/remove", s.handleAdminAccessRemove)
	mux.HandleFunc("/api/v1/admin/access/check", s.handleAdminAccessCheck)
	mux.HandleFunc("/api/v1/admin/user", s.handleAdminUserProfile)
	mux.HandleFunc("/api/v1/admin/settings", s.handleAdminSettingsGet)
	mux.HandleFunc("/api/v1/admin/settings/update", s.handleAdminSettingsUpdate)
	mux.HandleFunc("/api/v1/admin/torbox/keys", s.handleAdminTorboxKeys)
	mux.HandleFunc("/api/v1/admin/announcements/add", s.handleAdminAnnouncementsAdd)
	mux.HandleFunc("/api/v1/admin/announcements/remove", s.handleAdminAnnouncementsRemove)
	mux.HandleFunc("/api/v1/admin/announcements/clear", s.handleAdminAnnouncementsClear)
	mux.HandleFunc("/api/v1/admin/discord/guild", s.handleAdminDiscordGuild)
	mux.HandleFunc("/api/v1/admin/game-sources", s.handleAdminGameSources)
	mux.HandleFunc("/api/v1/admin/game-sources/sync", s.handleAdminSyncGameSources)

	// ─── Compatibility /v1/* aliases (session + token auth) ───
	mux.HandleFunc("/v1/me", s.handleMe)
	mux.HandleFunc("/v1/history", s.handleHistory)
	mux.HandleFunc("/v1/progress", s.handleProgress)
	mux.HandleFunc("/v1/add-torrent", s.handleAddTorrent)
	mux.HandleFunc("/v1/add-torrent-file", s.handleAddTorrentFile)
	mux.HandleFunc("/v1/add-webdl", s.handleAddWebdl)
	mux.HandleFunc("/v1/torrents/magnettofile", s.handleMagnetToFile)
	mux.HandleFunc("/v1/torrents/exportdata", s.handleExportData)
	mux.HandleFunc("/v1/search", s.handleSearch)
	mux.HandleFunc("/v1/tmdb/search", s.handleTMDBSearch)
	mux.HandleFunc("/v1/anilist/search", s.handleAniListSearch)
	mux.HandleFunc("/v1/tokens", s.handleTokens)
	mux.HandleFunc("/v1/tokens/revoke", s.handleTokenRevoke)
	mux.HandleFunc("/v1/remove-download", s.handleRemoveDownload)
	mux.HandleFunc("/v1/remove-downloads", s.handleRemoveDownloads)
	mux.HandleFunc("/v1/download/rename", s.handleRenameDownload)
	mux.HandleFunc("/v1/regenerate", s.handleRegenerate)
	mux.HandleFunc("/v1/queue-status", s.handleQueueStatus)
	mux.HandleFunc("/v1/speedtest", s.handleSpeedtest)
	mux.HandleFunc("GET /v1/queue", s.handleQueueItems)
	mux.HandleFunc("DELETE /v1/queue/{id}", s.handleQueueRemove)
	mux.HandleFunc("PATCH /v1/queue/{id}/position", s.handleQueueMove)
	mux.HandleFunc("/v1/user/profile", s.handleUserProfile)
	mux.HandleFunc("/v1/user/ftp", s.handleUserFtp)
	mux.HandleFunc("/v1/ftp/send", s.handleFtpSend)
	mux.HandleFunc("/v1/hosters", s.handleHosters)
	mux.HandleFunc("/v1/user/cloud", s.handleUserCloud)
	mux.HandleFunc("/v1/integration/", s.handleIntegration)
	mux.HandleFunc("/v1/announcements", s.handleAnnouncementsGet)

	// Admin routes
	mux.HandleFunc("/v1/admin/history", s.handleAdminHistory)
	mux.HandleFunc("/v1/admin/access", s.handleAdminAccessGet)
	mux.HandleFunc("/v1/admin/access/toggle", s.handleAdminAccessToggle)
	mux.HandleFunc("/v1/admin/access/add", s.handleAdminAccessAdd)
	mux.HandleFunc("/v1/admin/access/remove", s.handleAdminAccessRemove)
	mux.HandleFunc("/v1/admin/access/check", s.handleAdminAccessCheck)
	mux.HandleFunc("/v1/admin/user", s.handleAdminUserProfile)
	mux.HandleFunc("/v1/admin/settings", s.handleAdminSettingsGet)
	mux.HandleFunc("/v1/admin/settings/update", s.handleAdminSettingsUpdate)
	mux.HandleFunc("/v1/admin/torbox/keys", s.handleAdminTorboxKeys)
	mux.HandleFunc("/v1/admin/announcements/add", s.handleAdminAnnouncementsAdd)
	mux.HandleFunc("/v1/admin/announcements/remove", s.handleAdminAnnouncementsRemove)
	mux.HandleFunc("/v1/admin/announcements/clear", s.handleAdminAnnouncementsClear)
	mux.HandleFunc("/v1/admin/discord/guild", s.handleAdminDiscordGuild)
	mux.HandleFunc("/v1/search/games", s.handleSearchGames)
	mux.HandleFunc("/v1/search/games/downloads", s.handleGameDownloads)
	mux.HandleFunc("/v1/admin/game-sources", s.handleAdminGameSources)
	mux.HandleFunc("/v1/admin/game-sources/sync", s.handleAdminSyncGameSources)

	// Model Context Protocol (MCP) SSE endpoints
	s.RegisterMCPRoutes(mux)
}

func (s *Server) Start() error {
	log.Printf("Proxy server starting on port %s", s.port)
	if err := s.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("proxy server error: %w", err)
	}
	return nil
}

func (s *Server) Stop() {
	log.Println("Shutting down proxy server...")
	if err := s.httpServer.Shutdown(context.Background()); err != nil {
		log.Printf("Error shutting down proxy server: %v", err)
	}
}

// ─── Unified Auth ───

// resolveUser tries session cookie first, then Bearer token.
// Returns the discord user ID and whether auth succeeded.
// Handles rate limiting and access control for token-authenticated requests.
func (s *Server) resolveUser(w http.ResponseWriter, r *http.Request) (userID string, ok bool) {
	// Try session cookie first
	if cookie, err := r.Cookie("relais_session"); err == nil {
		id, _, _, valid := s.store.GetSessionUser(cookie.Value)
		if valid {
			if allowed, reason := s.CheckAccess(id); !allowed {
				jsonError(w, http.StatusForbidden, reason)
				return "", false
			}
			return id, true
		}
	}

	// Try Bearer token
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		token := strings.TrimPrefix(auth, "Bearer ")
		if token != "" {
			id, valid := s.store.GetAPIUser(token)
			if valid {
				if allowed, reason := s.CheckAccess(id); !allowed {
					jsonError(w, http.StatusForbidden, reason)
					return "", false
				}
				// Rate limit check for token-auth users (not admins)
				if !s.IsAdmin(id) {
					if s.store.GetSetting("public_api_enabled", "true") != "true" {
						jsonError(w, http.StatusForbidden, "Public API is currently disabled by administrators")
						return "", false
					}
					if !s.CheckRateLimit(id) {
						jsonError(w, http.StatusTooManyRequests, "Rate limit exceeded. Please wait before making another request.")
						return "", false
					}
				}
				return id, true
			}
		}
	}

	jsonError(w, http.StatusUnauthorized, "Unauthorized")
	return "", false
}

// resolveAdmin is like resolveUser but also requires admin privileges.
func (s *Server) resolveAdmin(w http.ResponseWriter, r *http.Request) (userID string, ok bool) {
	id, authed := s.resolveUser(w, r)
	if !authed {
		return "", false
	}
	if !s.IsAdmin(id) {
		jsonError(w, http.StatusForbidden, "Admin access required")
		return "", false
	}
	return id, true
}

// getUserDetails returns username and avatar for a user
func (s *Server) getUserDetails(userID string) (username, avatar string) {
	username, avatar = s.store.GetUserProfile(userID)
	if username == "" {
		username = "API User"
	}
	return
}

// ─── Download Registration ───

// RegisterDownload creates a permanent proxy token for a download and returns the full proxy URL.
func (s *Server) RegisterDownload(downloadType string, id int, clientIndex int) string {
	token := generateToken()

	if err := s.store.SaveDownloadLink(token, downloadType, id, clientIndex); err != nil {
		log.Printf("Warning: failed to persist proxy link to database: %v", err)
	}

	s.mu.Lock()
	s.downloads[token] = &DownloadEntry{
		Type:        downloadType,
		ID:          id,
		ClientIndex: clientIndex,
	}
	s.mu.Unlock()

	proxyURL := fmt.Sprintf("%s/dl/%s", s.baseURL, token)
	log.Printf("Registered proxy link for %s #%d (client #%d): %s", downloadType, id, clientIndex+1, proxyURL)
	return proxyURL
}

// GetBaseURL returns the base URL of the proxy server
func (s *Server) GetBaseURL() string {
	return s.baseURL
}

// RegisterDownloadWithUser registers a proxy token and also saves it to the user's history
func (s *Server) RegisterDownloadWithUser(downloadType string, id int, clientIndex int, userID string, name string, size int64, sourceURL ...string) (string, int) {
	status := 0
	fileToken := generateToken()
	linkToken := generateToken()

	src := ""
	if len(sourceURL) > 0 {
		src = sourceURL[0]
	}

	if userID != "" {
		existingLinkToken, sameUser, exists := s.store.FindExistingDownload(downloadType, id, userID)
		if exists {
			if sameUser {
				proxyURL := fmt.Sprintf("%s/dl/%s", s.baseURL, existingLinkToken)
				return proxyURL, 1
			}
			status = 2
			size = 0
		}
	}

	if err := s.store.SaveDownloadLink(linkToken, downloadType, id, clientIndex); err != nil {
		log.Printf("Warning: failed to persist proxy link to database: %v", err)
	}

	s.mu.Lock()
	s.downloads[linkToken] = &DownloadEntry{
		Type:        downloadType,
		ID:          id,
		ClientIndex: clientIndex,
	}
	s.mu.Unlock()

	if userID != "" {
		if err := s.store.SaveHistory(userID, fileToken, linkToken, name, downloadType, id, clientIndex, size, src); err != nil {
			log.Printf("Warning: failed to save download history: %v", err)
		} else if size == 0 && status == 0 {
			go s.pollDownloadSize(downloadType, id, clientIndex, fileToken)
		}
	}

	proxyURL := fmt.Sprintf("%s/dl/%s", s.baseURL, linkToken)
	log.Printf("Registered proxy link for %s #%d (client #%d): %s (User: %s)", downloadType, id, clientIndex+1, proxyURL, userID)
	return proxyURL, status
}

func (s *Server) pollDownloadSize(downloadType string, id, clientIndex int, fileToken string) {
	sizeFound := false
	nameFound := false
	for i := 0; i < 20; i++ {
		time.Sleep(5 * time.Second)
		adapter := s.getAdapterForType(downloadType, clientIndex)
		if adapter == nil {
			continue
		}
		info, err := adapter.GetInfo(id)
		if err != nil {
			continue
		}

		name := ""
		if info.Name != "" && info.Name != "Getting info..." {
			name = info.Name
			nameFound = true
		}

		if info.Size > 0 && !sizeFound {
			s.store.UpdateHistorySize(fileToken, info.Size, name)
			sizeFound = true
			if nameFound {
				break
			}
		} else if nameFound && !sizeFound {
			// Name found but size not yet, continue waiting
			continue
		} else if nameFound && sizeFound {
			// Both found, update name and break
			s.store.UpdateHistorySize(fileToken, info.Size, name)
			break
		}

		// If only size was found before but now we have the name, update
		if sizeFound && nameFound {
			s.store.UpdateHistorySize(fileToken, info.Size, name)
			break
		}
	}
}

// ─── Adapter Resolution ───

// getAdapter returns the correct DownloadAdapter for a download entry.
func (s *Server) getAdapter(entry *DownloadEntry) torbox.DownloadAdapter {
	return s.getAdapterForType(entry.Type, entry.ClientIndex)
}

func (s *Server) getAdapterForType(dlType string, clientIndex int) torbox.DownloadAdapter {
	client := s.clientPool.GetClient(clientIndex)
	switch dlType {
	case "torrent":
		return &torbox.TorrentAdapter{Client: client}
	case "webdl":
		return &torbox.WebDLAdapter{Client: client}
	default:
		return nil
	}
}

// ─── Download Handler ───

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.TrimPrefix(r.URL.Path, "/dl/")
	parts := strings.SplitN(rawPath, "/", 2)
	token := parts[0]
	if token == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Missing download token."})
		return
	}

	s.mu.RLock()
	entry, exists := s.downloads[token]
	s.mu.RUnlock()

	if !exists {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Download link not found or has expired."})
		return
	}

	fileID := -1
	if fID := r.URL.Query().Get("file_id"); fID != "" {
		if parsed, err := strconv.Atoi(fID); err == nil {
			fileID = parsed
		}
	}

	if isSocialCrawler(r.UserAgent()) {
		s.handlePreview(w, r, entry, token, fileID)
		return
	}

	adapter := s.getAdapter(entry)
	if adapter == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Unknown download type."})
		return
	}

	forceZip := r.URL.Query().Get("zip") == "true" ||
		r.URL.Query().Get("zip") == "1" ||
		r.URL.Query().Get("zip_link") == "true" ||
		(len(parts) > 1 && strings.HasSuffix(strings.ToLower(parts[1]), ".zip"))

	isSingleFile := false
	var singleFile torbox.TorrentFile
	isSingleArchive := false

	// If no specific file_id was requested, check if the download contains only a single file:
	if fileID == -1 {
		if info, err := adapter.GetInfo(entry.ID); err == nil && info != nil && len(info.Files) == 1 {
			isSingleFile = true
			singleFile = info.Files[0]
			singleFileName := strings.ToLower(singleFile.Name)
			isSingleArchive = strings.HasSuffix(singleFileName, ".zip") ||
				strings.HasSuffix(singleFileName, ".rar") ||
				strings.HasSuffix(singleFileName, ".7z") ||
				strings.HasSuffix(singleFileName, ".tar") ||
				strings.HasSuffix(singleFileName, ".gz") ||
				strings.HasSuffix(singleFileName, ".bz2") ||
				strings.HasSuffix(singleFileName, ".xz")

			// For single files, fetch that file directly from TorBox
			fileID = singleFile.ID
		}
	} else {
		if info, err := adapter.GetInfo(entry.ID); err == nil && info != nil {
			for _, f := range info.Files {
				if f.ID == fileID {
					isSingleFile = true
					singleFile = f
					singleFileName := strings.ToLower(f.Name)
					isSingleArchive = strings.HasSuffix(singleFileName, ".zip") ||
						strings.HasSuffix(singleFileName, ".rar") ||
						strings.HasSuffix(singleFileName, ".7z") ||
						strings.HasSuffix(singleFileName, ".tar") ||
						strings.HasSuffix(singleFileName, ".gz") ||
						strings.HasSuffix(singleFileName, ".bz2") ||
						strings.HasSuffix(singleFileName, ".xz")
					break
				}
			}
		}
	}

	// Query custom name for this download token (if set by the user)
	customName, origName, _ := s.store.GetDownloadNameForToken(token)

	if !s.proxyMode && customName == "" {
		rawIP := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0])
		if rawIP == "" {
			if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
				rawIP = host
			} else {
				rawIP = r.RemoteAddr
			}
		}
		userIP := ""
		if ip, err := netip.ParseAddr(strings.TrimSpace(rawIP)); err == nil {
			userIP = ip.String()
		}

		permalinkFileID := fileID
		if forceZip && !isSingleArchive {
			permalinkFileID = -1
		}

		log.Printf("Redirecting download to CDN for %s #%d (client #%d) IP: %s (forceZip: %v, fileID: %d)", entry.Type, entry.ID, entry.ClientIndex+1, userIP, forceZip, permalinkFileID)
		permalink := adapter.GetPermalink(entry.ID, permalinkFileID, userIP)
		http.Redirect(w, r, permalink, http.StatusFound)
		return
	}

	downloadURL, err := adapter.RequestURL(entry.ID, fileID, "")
	if err != nil {
		log.Printf("Failed to get fresh TorBox download URL for %s #%d: %v", entry.Type, entry.ID, err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Failed to retrieve download link from TorBox. The file may still be processing or is no longer available."})
		return
	}

	log.Printf("Proxying download for %s #%d (client #%d)", entry.Type, entry.ID, entry.ClientIndex+1)

	reqDownload, err := http.NewRequest("GET", downloadURL, nil)
	if err != nil {
		log.Printf("Failed to create request for TorBox: %v", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Failed to fetch file from TorBox."})
		return
	}

	// Forward Range header only for direct non-zip downloads to support multithreaded downloads and pause/resume
	if !forceZip {
		if rangeHeader := r.Header.Get("Range"); rangeHeader != "" {
			reqDownload.Header.Set("Range", rangeHeader)
		}
	}

	resp, err := sharedDownloadHTTPClient.Do(reqDownload)
	if err != nil {
		log.Printf("Failed to fetch file from TorBox: %v", err)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Failed to fetch file from TorBox."})
		return
	}
	defer resp.Body.Close()

	// If forcing zip for a single file that is not already an archive, stream and package it on the fly
	// with a sanitized internal folder name (stripping extensions like .mp4).
	if forceZip && isSingleFile && !isSingleArchive {
		effectiveName := origName
		if customName != "" {
			effectiveName = customName
		}
		if effectiveName == "" {
			effectiveName = singleFile.Name
		}
		if effectiveName == "" {
			effectiveName = "download"
		}

		zipFilename := cleanZipFilename(effectiveName)
		folderName := cleanZipFolderName(effectiveName)

		fileBaseName := singleFile.ShortName
		if fileBaseName == "" {
			fileBaseName = filepath.Base(singleFile.Name)
		}
		if fileBaseName == "" || fileBaseName == "." {
			fileBaseName = singleFile.Name
		}
		if customName != "" {
			fileBaseName = formatCustomDownloadFilename(customName, fileBaseName, origName)
		}

		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", formatContentDisposition(zipFilename))
		w.WriteHeader(http.StatusOK)

		zipWriter := zip.NewWriter(w)
		header := &zip.FileHeader{
			Name:     folderName + "/" + fileBaseName,
			Method:   zip.Store,
			Modified: time.Now(),
		}
		if resp.ContentLength > 0 {
			header.UncompressedSize64 = uint64(resp.ContentLength)
		}

		fw, err := zipWriter.CreateHeader(header)
		if err != nil {
			log.Printf("Failed to create zip header for %s #%d: %v", entry.Type, entry.ID, err)
			return
		}

		buf := make([]byte, 128*1024)
		written, err := io.CopyBuffer(fw, resp.Body, buf)
		if err != nil {
			log.Printf("Error streaming file into zip for %s #%d: %v (wrote %d bytes)", entry.Type, entry.ID, err, written)
			return
		}

		if err := zipWriter.Close(); err != nil {
			log.Printf("Error closing zip writer for %s #%d: %v", entry.Type, entry.ID, err)
			return
		}

		log.Printf("Successfully packaged and streamed single file in zip (%d bytes) for %s #%d", written, entry.Type, entry.ID)
		return
	}

	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}

	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		cd = strings.ReplaceAll(cd, ".zip.zip", ".zip")
		var upstreamFilename string
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			upstreamFilename = params["filename"]
		}

		var finalFilename string
		if customName != "" {
			finalFilename = formatCustomDownloadFilename(customName, upstreamFilename, origName)
		} else {
			finalFilename = upstreamFilename
			if finalFilename == "" {
				finalFilename = origName
			}
		}

		if forceZip {
			finalFilename = cleanZipFilename(finalFilename)
		}
		w.Header().Set("Content-Disposition", formatContentDisposition(finalFilename))
	} else {
		finalFilename := origName
		if customName != "" {
			finalFilename = formatCustomDownloadFilename(customName, "", origName)
		}
		if forceZip {
			finalFilename = cleanZipFilename(finalFilename)
		}
		w.Header().Set("Content-Disposition", formatContentDisposition(finalFilename))
	}

	if ar := resp.Header.Get("Accept-Ranges"); ar != "" {
		w.Header().Set("Accept-Ranges", ar)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}

	w.WriteHeader(resp.StatusCode)

	// Use a standard 128KB buffer for streaming (avoids TCP slow-start issues on large buffers)
	buf := make([]byte, 128*1024)
	written, err := io.CopyBuffer(w, resp.Body, buf)
	if err != nil {
		log.Printf("Error streaming download for %s #%d: %v (wrote %d bytes)", entry.Type, entry.ID, err, written)
		return
	}

	log.Printf("Successfully streamed %d bytes for %s #%d", written, entry.Type, entry.ID)
}

func isSocialCrawler(userAgent string) bool {
	userAgent = strings.ToLower(userAgent)
	bots := []string{
		"discordbot", "slackbot", "twitterbot", "facebookexternalhit",
		"telegrambot", "whatsapp", "vkshare", "skypeuripreview",
		"linkedinbot", "embedly", "pinterest", "fluxerbot",
	}
	for _, bot := range bots {
		if strings.Contains(userAgent, bot) {
			return true
		}
	}
	return false
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request, entry *DownloadEntry, token string, fileID int) {
	adapter := s.getAdapter(entry)
	if adapter == nil {
		return
	}

	var fileName string
	var fileSize int64
	var fileType string = "File"

	info, err := adapter.GetInfo(entry.ID)
	if err == nil && info != nil {
		if fileID >= 0 {
			for _, f := range info.Files {
				if f.ID == fileID {
					fileName = f.Name
					fileSize = f.Size
					break
				}
			}
		}
		if fileName == "" {
			fileName = info.Name
			fileSize = info.Size
			if entry.Type == "torrent" {
				fileType = "Torrent Archive"
			} else {
				fileType = "Web Download"
			}
		}
	}

	if fileName == "" {
		fileName = "relais File"
		fileSize = 0
	} else if ext := filepath.Ext(fileName); len(ext) > 1 {
		fileType = strings.ToUpper(ext[1:2]) + strings.ToLower(ext[2:])
	}

	downloadURL := fmt.Sprintf("%s/dl/%s", s.baseURL, token)
	if fileID >= 0 {
		downloadURL += fmt.Sprintf("?file_id=%d", fileID)
	}

	ogParams := url.Values{}
	ogParams.Set("name", fileName)
	ogParams.Set("size", formatBytes(fileSize))
	ogParams.Set("hash", token)
	ogParams.Set("type", fileType)
	ogImageURL := fmt.Sprintf("%s/og-image?%s", s.baseURL, ogParams.Encode())

	previewData := PreviewData{
		FileName:    fileName,
		FileType:    fileType,
		FileSize:    formatBytes(fileSize),
		BaseURL:     s.baseURL,
		DownloadURL: downloadURL,
		FileHash:    token,
		OgImageURL:  ogImageURL,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	previewTemplate.Execute(w, previewData)
}

func (s *Server) handleOgImage(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		name = "Unknown File"
	}
	size := r.URL.Query().Get("size")
	if size == "" {
		size = "0 B"
	}
	hash := r.URL.Query().Get("hash")
	if hash == "" {
		hash = "N/A"
	}
	itemType := r.URL.Query().Get("type")
	if itemType == "" {
		itemType = "unknown"
	}

	imgData, err := GenerateOGImage(name, size, hash, itemType)
	if err != nil {
		log.Printf("Failed to generate OG image natively: %v", err)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Write(iconTransparentBytes)
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Write(imgData)
}

// ─── Viewer ───

type MediaItem struct {
	ID          int
	Name        string
	Type        string
	SizeStr     string
	ViewerURL   string
	DownloadURL string
}

type Subtitle struct {
	Name string
	URL  string
}

type ViewerData struct {
	Title           string
	DownloadURL     string
	BrowseURL       string
	ActiveID        int
	ActiveType      string
	ActiveMime      string
	ActiveStreamURL string
	MediaList       []MediaItem
	Subtitles       []Subtitle
}

func (s *Server) handleView(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, "/view/")
	if token == "" {
		http.Error(w, "Missing download token", http.StatusBadRequest)
		return
	}

	s.mu.RLock()
	entry, exists := s.downloads[token]
	s.mu.RUnlock()

	if !exists {
		http.Error(w, "View link not found or expired", http.StatusNotFound)
		return
	}

	adapter := s.getAdapter(entry)
	if adapter == nil {
		http.Error(w, "Unknown download type", http.StatusInternalServerError)
		return
	}

	data := ViewerData{
		DownloadURL: fmt.Sprintf("%s/dl/%s", s.baseURL, token),
		BrowseURL:   fmt.Sprintf("%s/browse/%s", s.baseURL, token),
	}

	activeFileID := -1
	if fID := r.URL.Query().Get("file_id"); fID != "" {
		if parsed, err := strconv.Atoi(fID); err == nil {
			activeFileID = parsed
		}
	}

	info, err := adapter.GetInfo(entry.ID)
	if err != nil {
		http.Error(w, "Failed to get info", http.StatusInternalServerError)
		return
	}

	data.Title = info.Name
	files := info.Files

	var subs []torbox.TorrentFile
	var mediaFiles []torbox.TorrentFile

	for _, f := range files {
		mt := getMediaType(f.Name)
		if mt != "" {
			mediaFiles = append(mediaFiles, f)
		} else if strings.HasSuffix(strings.ToLower(f.Name), ".srt") || strings.HasSuffix(strings.ToLower(f.Name), ".vtt") {
			subs = append(subs, f)
		}
	}

	if len(mediaFiles) == 0 {
		http.Error(w, "No media files found in this download", http.StatusNotFound)
		return
	}

	var activeFile *torbox.TorrentFile
	if activeFileID >= 0 {
		for _, f := range mediaFiles {
			if f.ID == activeFileID {
				activeFile = &f
				break
			}
		}
	}
	if activeFile == nil {
		activeFile = &mediaFiles[0]
	}

	data.ActiveID = activeFile.ID
	data.ActiveType = getMediaType(activeFile.Name)
	data.ActiveStreamURL = fmt.Sprintf("%s/dl/%s?file_id=%d", s.baseURL, token, activeFile.ID)
	data.ActiveMime = guessMimeType(activeFile.Name)

	for _, f := range mediaFiles {
		data.MediaList = append(data.MediaList, MediaItem{
			ID:          f.ID,
			Name:        f.ShortName,
			Type:        getMediaType(f.Name),
			SizeStr:     formatBytes(f.Size),
			ViewerURL:   fmt.Sprintf("%s/view/%s?file_id=%d", s.baseURL, token, f.ID),
			DownloadURL: fmt.Sprintf("%s/dl/%s?file_id=%d", s.baseURL, token, f.ID),
		})
	}

	activeBaseName := getBaseName(activeFile.ShortName)
	for _, sub := range subs {
		if len(mediaFiles) == 1 || strings.Contains(sub.ShortName, activeBaseName) || strings.Contains(activeBaseName, getBaseName(sub.ShortName)) {
			data.Subtitles = append(data.Subtitles, Subtitle{
				Name: sub.ShortName,
				URL:  fmt.Sprintf("%s/dl/%s?file_id=%d", s.baseURL, token, sub.ID),
			})
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := viewerTemplate.Execute(w, data); err != nil {
		log.Printf("Error executing viewer template: %v", err)
	}
}

// ─── File Browser ───

type BrowseFile struct {
	ID          int
	Name        string
	Size        int64
	SizeStr     string
	Category    string
	Icon        template.HTML
	Extension   string
	ViewerURL   string
	ReaderURL   string
	DownloadURL string
}

type BrowseData struct {
	Title           string
	TotalSize       string
	FileCount       int
	DownloadURL     string
	ZipURL          string
	ZipFilename     string
	ShowZip         bool
	IsSingleArchive bool
	Token           string
	Files           []BrowseFile
	ErrorMessage    string
}

type PreviewData struct {
	FileName    string
	FileType    string
	FileSize    string
	BaseURL     string
	DownloadURL string
	FileHash    string
	OgImageURL  string
}

func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, "/browse/")
	if token == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Missing download token."})
		return
	}

	s.mu.RLock()
	entry, exists := s.downloads[token]
	s.mu.RUnlock()

	if !exists {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Download link not found or has expired."})
		return
	}

	adapter := s.getAdapter(entry)
	if adapter == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, BrowseData{Title: "Error", ErrorMessage: "Unknown download type."})
		return
	}

	info, err := adapter.GetInfo(entry.ID)
	if err != nil {
		data := BrowseData{
			Title:        "Not Ready",
			ErrorMessage: "This download is still processing or could not be found. Please check back later.",
			Token:        token,
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, data)
		return
	}

	if len(info.Files) == 0 {
		data := BrowseData{
			Title:        "Processing...",
			ErrorMessage: "The files for this download are currently being prepared on Torbox. Please try again in a few moments.",
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		browserTemplate.Execute(w, data)
		return
	}

	isSingleArchive := false
	if len(info.Files) == 1 {
		singleExt := strings.ToLower(filepath.Ext(info.Files[0].Name))
		if singleExt == ".zip" || singleExt == ".rar" || singleExt == ".7z" || singleExt == ".tar" || singleExt == ".gz" || singleExt == ".bz2" || singleExt == ".xz" {
			isSingleArchive = true
		}
	}

	showZip := len(info.Files) > 1 || (len(info.Files) == 1 && !isSingleArchive)

	customName, origName, _ := s.store.GetDownloadNameForToken(token)
	effectiveZipName := info.Name
	if customName != "" {
		effectiveZipName = customName
	} else if origName != "" {
		effectiveZipName = origName
	}
	zipFilename := cleanZipFilename(effectiveZipName)

	data := BrowseData{
		Title:           info.Name,
		TotalSize:       formatBytes(info.Size),
		FileCount:       len(info.Files),
		DownloadURL:     fmt.Sprintf("%s/dl/%s", s.baseURL, token),
		ZipURL:          fmt.Sprintf("%s/dl/%s?zip=true", s.baseURL, token),
		ZipFilename:     zipFilename,
		ShowZip:         showZip,
		IsSingleArchive: isSingleArchive,
		Token:           token,
	}

	for _, f := range info.Files {
		cat := getFileCategory(f.Name)
		ext := getExtension(f.Name)

		bf := BrowseFile{
			ID:          f.ID,
			Name:        f.ShortName,
			Size:        f.Size,
			SizeStr:     formatBytes(f.Size),
			Category:    cat,
			Icon:        getCategoryIcon(cat),
			Extension:   ext,
			DownloadURL: fmt.Sprintf("%s/dl/%s?file_id=%d", s.baseURL, token, f.ID),
		}

		if cat == "video" || cat == "image" {
			bf.ViewerURL = fmt.Sprintf("%s/view/%s?file_id=%d", s.baseURL, token, f.ID)
		}
		if cat == "text" {
			bf.ReaderURL = fmt.Sprintf("%s/read/%s?file_id=%d", s.baseURL, token, f.ID)
		}

		data.Files = append(data.Files, bf)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := browserTemplate.Execute(w, data); err != nil {
		log.Printf("Error executing browser template: %v", err)
	}
}

// ─── Text Reader ───

type ReaderData struct {
	FileName    string
	FileSize    string
	BrowseURL   string
	ContentURL  string
	DownloadURL string
}

func (s *Server) handleRead(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, "/read/")
	if token == "" {
		http.Error(w, "Missing download token", http.StatusBadRequest)
		return
	}

	s.mu.RLock()
	entry, exists := s.downloads[token]
	s.mu.RUnlock()

	if !exists {
		http.Error(w, "Link not found or expired", http.StatusNotFound)
		return
	}

	fileID := -1
	if fID := r.URL.Query().Get("file_id"); fID != "" {
		if parsed, err := strconv.Atoi(fID); err == nil {
			fileID = parsed
		}
	}

	if fileID < 0 {
		http.Error(w, "Missing file_id parameter", http.StatusBadRequest)
		return
	}

	adapter := s.getAdapter(entry)
	if adapter == nil {
		http.Error(w, "Unknown download type", http.StatusInternalServerError)
		return
	}

	info, err := adapter.GetInfo(entry.ID)
	if err != nil {
		http.Error(w, "Failed to get info", http.StatusInternalServerError)
		return
	}

	var fileName string
	var fileSize int64
	for _, f := range info.Files {
		if f.ID == fileID {
			fileName = f.ShortName
			fileSize = f.Size
			break
		}
	}

	if fileName == "" {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	data := ReaderData{
		FileName:    fileName,
		FileSize:    formatBytes(fileSize),
		BrowseURL:   fmt.Sprintf("%s/browse/%s", s.baseURL, token),
		ContentURL:  fmt.Sprintf("%s/dl/%s?file_id=%d", s.baseURL, token, fileID),
		DownloadURL: fmt.Sprintf("%s/dl/%s?file_id=%d", s.baseURL, token, fileID),
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := readerTemplate.Execute(w, data); err != nil {
		log.Printf("Error executing reader template: %v", err)
	}
}

// ─── Access Control ───

// CheckAccess verifies if a user (internal UUID or Discord Snowflake) is allowed to use the bot/dashboard.
func (s *Server) CheckAccess(userID string) (bool, string) {
	if s.IsAdmin(userID) {
		return true, ""
	}

	whitelistEnabled, blacklistEnabled := s.store.GetAccessSettings()

	// access_list.user_id stores internal UUIDs; translate Discord Snowflakes if needed.
	lookupID := userID
	if !strings.Contains(userID, "-") {
		if internalID, err := s.store.GetUserByProvider("discord", userID); err == nil && internalID != "" {
			lookupID = internalID
		}
	}

	listType, err := s.store.CheckAccess(lookupID)
	if err != nil && err != sql.ErrNoRows {
		log.Printf("[access] CheckAccess lookup failed for %s: %v", lookupID, err)
	}

	if whitelistEnabled == "true" {
		if err == nil && listType == "whitelist" {
			return true, ""
		}
		return false, "This bot is restricted to whitelisted users."
	}

	if blacklistEnabled == "true" {
		if err == nil && listType == "blacklist" {
			return false, "You have been blocked from using this bot."
		}
	}

	return true, ""
}

// GetUserByProvider resolves a provider ID (e.g., Discord Snowflake) to the internal user UUID.
func (s *Server) GetUserByProvider(provider, providerID string) (string, error) {
	return s.store.GetUserByProvider(provider, providerID)
}

// FindExistingDownload checks if a download already exists in history and whether userID owns a copy.
func (s *Server) FindExistingDownload(dlType string, downloadID int, userID string) (linkToken string, sameUser bool, exists bool) {
	return s.store.FindExistingDownload(dlType, downloadID, userID)
}

func (s *Server) IsAdmin(userID string) bool {
	for _, adminID := range s.adminUsers {
		if adminID == userID {
			return true
		}
	}

	providerID := s.store.GetProviderID(userID)
	if providerID != "" {
		for _, adminID := range s.adminUsers {
			if adminID == providerID {
				return true
			}
		}
	}

	return false
}

func (s *Server) GetOrCreateUser(provider, providerID, username, avatar string) (string, error) {
	return s.store.GetOrCreateUser(provider, providerID, username, avatar)
}

// GetUserTotalSize returns the sum of sizes of all historical downloads for a user
func (s *Server) GetUserTotalSize(userID string) int64 {
	return s.store.GetUserTotalSize(userID)
}

// GetUserMonthlySize returns the sum of sizes of downloads for a user in the current month
func (s *Server) GetUserMonthlySize(userID string) int64 {
	return s.store.GetUserMonthlySize(userID)
}

// GetSetting delegates to the store
func (s *Server) GetSetting(key, defaultVal string) string {
	return s.store.GetSetting(key, defaultVal)
}

// SetSetting delegates to the store
func (s *Server) SetSetting(key, val string) error {
	return s.store.SetSetting(key, val)
}

// CheckRateLimit checks if a user is within rate limits
func (s *Server) CheckRateLimit(userID string) bool {
	delayMsStr := s.store.GetSetting("public_api_delay_ms", "0")
	if delayMsStr == "0" || delayMsStr == "" {
		return true
	}

	if s.IsAdmin(userID) {
		return true
	}

	delayMs, err := strconv.Atoi(delayMsStr)
	if err != nil || delayMs <= 0 {
		return true
	}

	s.apiRateLimitsMu.Lock()
	defer s.apiRateLimitsMu.Unlock()

	lastTime, exists := s.apiRateLimits[userID]
	now := time.Now()

	if exists {
		if now.Sub(lastTime).Milliseconds() < int64(delayMs) {
			return false
		}
	}

	s.apiRateLimits[userID] = now
	return true
}

// ─── Helpers ───

func getMediaType(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".mp4") || strings.HasSuffix(lower, ".mkv") || strings.HasSuffix(lower, ".webm") {
		return "video"
	}
	if strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") || strings.HasSuffix(lower, ".gif") || strings.HasSuffix(lower, ".webp") {
		return "image"
	}
	return ""
}

func getFileCategory(name string) string {
	lower := strings.ToLower(name)

	for _, ext := range []string{".mp4", ".mkv", ".webm", ".avi", ".mov", ".wmv", ".flv", ".m4v"} {
		if strings.HasSuffix(lower, ext) {
			return "video"
		}
	}
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".ico", ".tiff"} {
		if strings.HasSuffix(lower, ext) {
			return "image"
		}
	}
	for _, ext := range []string{".txt", ".nfo", ".log", ".md", ".csv", ".json", ".xml", ".yml", ".yaml", ".ini", ".cfg", ".conf"} {
		if strings.HasSuffix(lower, ext) {
			return "text"
		}
	}
	for _, ext := range []string{".mp3", ".flac", ".wav", ".aac", ".ogg", ".wma", ".m4a", ".opus"} {
		if strings.HasSuffix(lower, ext) {
			return "audio"
		}
	}
	for _, ext := range []string{".srt", ".vtt", ".ass", ".ssa", ".sub", ".idx"} {
		if strings.HasSuffix(lower, ext) {
			return "subtitle"
		}
	}
	for _, ext := range []string{".zip", ".rar", ".7z", ".tar", ".gz", ".bz2", ".xz", ".iso"} {
		if strings.HasSuffix(lower, ext) {
			return "archive"
		}
	}
	return "other"
}

func getCategoryIcon(category string) template.HTML {
	switch category {
	case "video":
		return template.HTML(`<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><polyline points="10 8 16 12 10 16 10 8"/></svg>`)
	case "image":
		return template.HTML(`<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/></svg>`)
	case "text":
		return template.HTML(`<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5L14.5 2z"/><polyline points="14 2 14 8 20 8"/><line x1="16" x2="8" y1="13" y2="13"/><line x1="16" x2="8" y1="17" y2="17"/><line x1="10" x2="8" y1="9" y2="9"/></svg>`)
	case "audio":
		return template.HTML(`<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/></svg>`)
	case "subtitle":
		return template.HTML(`<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="14" x="3" y="5" rx="2"/><path d="M7 15h4M15 15h2M7 11h2M13 11h4"/></svg>`)
	case "archive":
		return template.HTML(`<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M21 8v13H3V8"/><path d="M1 3h22v5H1z"/><path d="M10 12h4"/></svg>`)
	default:
		return template.HTML(`<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/></svg>`)
	}
}

func getExtension(name string) string {
	ext := filepath.Ext(name)
	if ext == "" {
		return "FILE"
	}
	return strings.ToUpper(strings.TrimPrefix(ext, "."))
}

func guessMimeType(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".mp4"):
		return "video/mp4"
	case strings.HasSuffix(lower, ".webm"):
		return "video/webm"
	case strings.HasSuffix(lower, ".mkv"):
		return "video/x-matroska"
	default:
		return ""
	}
}

func getBaseName(name string) string {
	if idx := strings.LastIndex(name, "."); idx > 0 {
		return name[:idx]
	}
	return name
}

func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

func generateToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", b)
	}
	return hex.EncodeToString(b)
}

func formatCustomDownloadFilename(customName, upstreamFilename, origName string) string {
	customName = strings.TrimSpace(customName)
	if customName == "" {
		if upstreamFilename != "" {
			return upstreamFilename
		}
		return origName
	}

	// If customName already has an extension, preserve it
	if filepath.Ext(customName) != "" {
		return customName
	}

	// Otherwise inherit extension from upstreamFilename or origName
	ext := filepath.Ext(upstreamFilename)
	if ext == "" {
		ext = filepath.Ext(origName)
	}
	if ext != "" {
		return customName + ext
	}
	return customName
}

func cleanZipFilename(filename string) string {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return "download.zip"
	}
	// Clean any double .zip suffixes first (.zip.zip, etc.)
	for strings.HasSuffix(strings.ToLower(filename), ".zip") {
		filename = strings.TrimSpace(filename[:len(filename)-4])
	}
	// If the remaining filename has compound or single extensions (like .tar.gz, .mp4, etc.), strip them
	for {
		ext := filepath.Ext(filename)
		if ext != "" && len(ext) >= 2 && len(ext) <= 6 {
			lowerExt := strings.ToLower(ext)
			// Don't strip if it looks like a version number (e.g. .0 or .1)
			if _, err := strconv.Atoi(strings.TrimPrefix(lowerExt, ".")); err == nil {
				break
			}
			filename = strings.TrimSuffix(filename, ext)
			if lowerExt == ".gz" || lowerExt == ".bz2" || lowerExt == ".xz" {
				continue // Check if preceded by .tar
			}
		}
		break
	}
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return "download.zip"
	}
	return filename + ".zip"
}

func cleanZipFolderName(filename string) string {
	return strings.TrimSuffix(cleanZipFilename(filename), ".zip")
}

func formatContentDisposition(filename string) string {
	cleanName := strings.ReplaceAll(filename, "\"", "\\\"")
	asciiName := sanitizeHeaderASCII(cleanName)
	utf8Name := url.PathEscape(filename)
	return fmt.Sprintf("attachment; filename=\"%s\"; filename*=UTF-8''%s", asciiName, utf8Name)
}

func sanitizeHeaderASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r > 31 && r < 127 && r != '"' && r != '\\' {
			b.WriteRune(r)
		} else if r > 127 {
			b.WriteRune('_')
		}
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		return "download"
	}
	return res
}
