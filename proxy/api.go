package proxy

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"relais/torbox"
	"relais/version"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── JSON Response Helpers ───

type apiResponse struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
}

func jsonOK(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(apiResponse{Success: true, Data: data})
}

func jsonError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(apiResponse{Success: false, Error: msg})
}

func generateAPIToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return "rls_" + hex.EncodeToString(b)
}

func (s *Server) handleRelayStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	keyCount := 0
	if s.clientPool != nil {
		keyCount = s.clientPool.GetClientCount()
	}
	dbEngine := "postgresql"
	if s.store != nil && s.store.IsSQLite() {
		dbEngine = "sqlite"
	}
	cacheOnly := false
	if s.store != nil {
		cacheOnly = s.store.GetSetting("cache_only", "false") == "true"
	}

	jsonOK(w, map[string]interface{}{
		"ok":          keyCount > 0,
		"service":     "relais",
		"version":     version.Version,
		"active_keys": keyCount,
		"cache_only":  cacheOnly,
		"database":    dbEngine,
	})
}

// ─── Unified Handlers (session + token auth via resolveUser) ───

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	username, avatar := s.getUserDetails(userID)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":             userID,
		"username":       username,
		"avatar_url":     avatar,
		"is_admin":       s.IsAdmin(userID),
		"search_enabled": s.store.GetSetting("search_enabled", "true") == "true",
	})
}

// HistoryItem represents an item in user's download history with resolved proxy links
type HistoryItem struct {
	Token           string    `json:"token"`
	LinkToken       string    `json:"link_token"`
	Name            string    `json:"name"`
	OriginalName    string    `json:"original_name,omitempty"`
	CustomName      string    `json:"custom_name,omitempty"`
	Type            string    `json:"type"`
	Size            int64     `json:"size"`
	CreatedAt       time.Time `json:"created_at"`
	BrowseURL       string    `json:"browse_url"`
	DownloadURL     string    `json:"download_url"`
	ZipURL          string    `json:"zip_url"`
	ShowZip         bool      `json:"show_zip"`
	IsSingleArchive bool      `json:"is_single_archive"`
	SourceURL       string    `json:"source_url"`
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	result, err := s.GetUserHistoryItems(userID, 0)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "Database error")
		return
	}

	// Asynchronously repair any entries with generic placeholder names or zero sizes
	go s.repairGenericNames(userID)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// GetUserHistoryItems returns the formatted download history items for a user
func (s *Server) GetUserHistoryItems(userID string, limit int) ([]HistoryItem, error) {
	items, err := s.store.GetUserHistory(userID)
	if err != nil {
		return nil, err
	}

	var result []HistoryItem
	for _, item := range items {
		activeToken := item.Token
		if item.LinkToken != "" {
			activeToken = item.LinkToken
		}

		showZip := false
		nameToCheck := strings.ToLower(item.Name)
		if item.OriginalName != "" {
			nameToCheck = strings.ToLower(item.OriginalName)
		}
		isArchiveByName := strings.HasSuffix(nameToCheck, ".zip") ||
			strings.HasSuffix(nameToCheck, ".rar") ||
			strings.HasSuffix(nameToCheck, ".7z") ||
			strings.HasSuffix(nameToCheck, ".tar") ||
			strings.HasSuffix(nameToCheck, ".gz") ||
			strings.HasSuffix(nameToCheck, ".bz2") ||
			strings.HasSuffix(nameToCheck, ".xz")

		isSingleArchive := isArchiveByName
		if !isArchiveByName {
			s.mu.RLock()
			entry, exists := s.downloads[activeToken]
			if !exists {
				entry, exists = s.downloads[item.Token]
			}
			s.mu.RUnlock()

			if exists && entry != nil {
				cacheKey := fmt.Sprintf("%d_%s_%d", entry.ClientIndex, entry.Type, entry.ID)
				if prog, found := s.downloadManager.GetProgress(cacheKey); found {
					if prog.FilesCount == 1 && prog.IsArchive {
						isSingleArchive = true
					}
					// Only true when it is exactly 1 single file and not an archive
					if prog.FilesCount == 1 && !prog.IsArchive {
						showZip = true
					}
				} else {
					adapter := s.getAdapterForType(entry.Type, entry.ClientIndex)
					if adapter != nil {
						if info, err := adapter.GetInfo(entry.ID); err == nil && info != nil {
							if len(info.Files) == 1 {
								singleExt := strings.ToLower(filepath.Ext(info.Files[0].Name))
								isArchive := singleExt == ".zip" || singleExt == ".rar" || singleExt == ".7z" || singleExt == ".tar" || singleExt == ".gz" || singleExt == ".bz2" || singleExt == ".xz"
								if isArchive {
									isSingleArchive = true
								} else {
									showZip = true
								}
							}
						}
					}
				}
			}
		}

		result = append(result, HistoryItem{
			Token:           activeToken,
			LinkToken:       item.LinkToken,
			Name:            item.Name,
			OriginalName:    item.OriginalName,
			CustomName:      item.CustomName,
			Type:            item.Type,
			Size:            item.Size,
			CreatedAt:       item.CreatedAt,
			BrowseURL:       fmt.Sprintf("%s/browse/%s", s.baseURL, activeToken),
			DownloadURL:     fmt.Sprintf("%s/dl/%s", s.baseURL, activeToken),
			ZipURL:          fmt.Sprintf("%s/dl/%s?zip=true", s.baseURL, activeToken),
			ShowZip:         showZip,
			IsSingleArchive: isSingleArchive,
			SourceURL:       item.SourceURL,
		})

		if limit > 0 && len(result) >= limit {
			break
		}
	}
	if result == nil {
		result = []HistoryItem{}
	}
	return result, nil
}

func (s *Server) handleRenameDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Token string `json:"token"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	token := strings.TrimSpace(req.Token)
	if token == "" {
		jsonError(w, http.StatusBadRequest, "Token is required")
		return
	}

	newName := sanitizeCustomFilename(req.Name)
	if len(newName) > 255 {
		newName = newName[:255]
	}

	displayName, err := s.store.SetCustomDownloadName(userID, token, newName)
	if err != nil {
		if err == sql.ErrNoRows {
			jsonError(w, http.StatusNotFound, "Download not found or unauthorized")
			return
		}
		log.Printf("Failed to rename download for user %s, token %s: %v", userID, token, err)
		jsonError(w, http.StatusInternalServerError, "Failed to rename download")
		return
	}

	jsonOK(w, map[string]interface{}{
		"token":       token,
		"name":        displayName,
		"custom_name": newName,
	})
}

func sanitizeCustomFilename(name string) string {
	name = strings.ReplaceAll(name, "\x00", "")
	name = strings.ReplaceAll(name, "\r", "")
	name = strings.ReplaceAll(name, "\n", "")
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	return strings.TrimSpace(name)
}

// repairGenericNames checks for history entries with placeholder names or missing sizes and updates them from TorBox.
func (s *Server) repairGenericNames(userID string) {
	entries, err := s.store.GetGenericNamedEntries(userID)
	if err != nil || len(entries) == 0 {
		return
	}

	for _, entry := range entries {
		adapter := s.getAdapterForType(entry.Type, entry.ClientIndex)
		if adapter == nil {
			continue
		}
		info, err := adapter.GetInfo(entry.DownloadID)
		if err != nil {
			continue
		}
		name := entry.Name
		if info.Name != "" && info.Name != "Getting info..." && info.Name != "Torrent" && info.Name != "Web Download" {
			name = info.Name
		}
		if info.Size > 0 || (name != "" && name != entry.Name) {
			s.store.UpdateHistorySize(entry.Token, info.Size, name)
			log.Printf("Repaired entry for %s: name=%s, size=%d", entry.Token, name, info.Size)
		}
	}
}

func (s *Server) handleProgress(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}
	isAdmin := s.IsAdmin(userID)

	tokens := r.URL.Query().Get("tokens")
	if tokens == "" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{})
		return
	}

	tokenList := strings.Split(tokens, ",")
	results := make(map[string]interface{})

	for _, token := range tokenList {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}

		if _, _, _, _, err := s.store.FindDownloadInfoByToken(token, userID, isAdmin); err != nil {
			continue
		}

		s.mu.RLock()
		entry, exists := s.downloads[token]
		s.mu.RUnlock()

		if !exists {
			continue
		}

		cacheKey := fmt.Sprintf("%d_%s_%d", entry.ClientIndex, entry.Type, entry.ID)
		prog, found := s.downloadManager.GetProgress(cacheKey)
		if found {
			results[token] = prog
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

func (s *Server) checkGBLimit(userID string) error {
	limitStr := s.store.GetSetting("user_gb_limit", "0")
	if limitStr == "0" || limitStr == "" {
		return nil
	}

	if s.IsAdmin(userID) {
		return nil
	}

	limitGB, err := strconv.ParseInt(limitStr, 10, 64)
	if err != nil || limitGB <= 0 {
		return nil
	}

	limitBytes := limitGB * 1024 * 1024 * 1024
	monthlyBytes := s.store.GetUserMonthlySize(userID)

	if monthlyBytes >= limitBytes {
		return fmt.Errorf("You have exceeded the maximum monthly download limit of %d GB set by the admin.", limitGB)
	}

	return nil
}

func (s *Server) handleAddTorrent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Link string `json:"link"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Link) == "" {
		jsonError(w, http.StatusBadRequest, "Field 'link' is required (magnet link)")
		return
	}

	qd, err := s.AddTorrentDownload(userID, req.Link)
	if err != nil {
		if strings.Contains(err.Error(), "limit") {
			jsonError(w, http.StatusForbidden, err.Error())
			return
		}
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonOK(w, map[string]interface{}{
		"success":  true,
		"status":   "queued",
		"queue_id": qd.ID,
		"message":  "Download added to queue.",
	})
}

// AddTorrentDownload queues a torrent/magnet download for the given user
func (s *Server) AddTorrentDownload(userID, link string) (*QueuedDownload, error) {
	if err := s.checkGBLimit(userID); err != nil {
		return nil, err
	}

	link = strings.TrimSpace(link)
	if link == "" {
		return nil, fmt.Errorf("field 'link' is required (magnet link)")
	}

	username, avatar := s.getUserDetails(userID)
	cacheOnly := s.store.GetSetting("cache_only", "false") == "true"

	qd := &QueuedDownload{
		userID:    userID,
		Username:  username,
		Avatar:    avatar,
		Type:      "torrent",
		Link:      link,
		CacheOnly: cacheOnly,
	}

	return s.downloadManager.Submit(qd)
}

func (s *Server) handleAddTorrentFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	if err := s.checkGBLimit(userID); err != nil {
		jsonError(w, http.StatusForbidden, err.Error())
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 15<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		jsonError(w, http.StatusBadRequest, "Failed to parse upload. Max file size is 10MB.")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		jsonError(w, http.StatusBadRequest, "No file uploaded")
		return
	}
	defer file.Close()

	fileName := header.Filename
	if !strings.HasSuffix(strings.ToLower(fileName), ".torrent") {
		jsonError(w, http.StatusBadRequest, "Only .torrent files are accepted")
		return
	}

	fileData, err := io.ReadAll(file)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "Failed to read file")
		return
	}

	username, avatar := s.getUserDetails(userID)
	cacheOnly := s.store.GetSetting("cache_only", "false") == "true"

	qd := &QueuedDownload{
		userID:    userID,
		Username:  username,
		Avatar:    avatar,
		Type:      "torrent_file",
		FileData:  fileData,
		FileName:  fileName,
		CacheOnly: cacheOnly,
	}

	qd, err = s.downloadManager.Submit(qd)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonOK(w, map[string]interface{}{
		"success":  true,
		"status":   "queued",
		"queue_id": qd.ID,
		"message":  "Download added to queue.",
	})
}

func (s *Server) handleAddWebdl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Link string `json:"link"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Link) == "" {
		jsonError(w, http.StatusBadRequest, "Field 'link' is required (download URL)")
		return
	}

	qd, err := s.AddWebdlDownload(userID, req.Link)
	if err != nil {
		if strings.Contains(err.Error(), "limit") {
			jsonError(w, http.StatusForbidden, err.Error())
			return
		}
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonOK(w, map[string]interface{}{
		"success":  true,
		"status":   "queued",
		"queue_id": qd.ID,
		"message":  "Download added to queue.",
	})
}

// AddWebdlDownload queues a direct/debrid web download for the given user
func (s *Server) AddWebdlDownload(userID, link string) (*QueuedDownload, error) {
	if s.store.GetSetting("cache_only", "false") == "true" {
		return nil, fmt.Errorf("cached-only mode is enabled; web downloads are currently disabled")
	}
	if err := s.checkGBLimit(userID); err != nil {
		return nil, err
	}

	link = strings.TrimSpace(link)
	if link == "" {
		return nil, fmt.Errorf("field 'link' is required (download URL)")
	}

	username, avatar := s.getUserDetails(userID)

	qd := &QueuedDownload{
		userID:    userID,
		Username:  username,
		Avatar:    avatar,
		Type:      "webdl",
		Link:      link,
		CacheOnly: false,
	}

	return s.downloadManager.Submit(qd)
}

func (s *Server) removeSingleDownload(token string, userID string, isAdmin bool) error {
	dlType, downloadID, clientIndex, err := s.store.FindDownloadForRemoval(token, userID, isAdmin)
	if err != nil {
		return fmt.Errorf("download not found or permission denied")
	}

	if s.store.GetSetting("remove_from_torbox_on_delete", "true") == "true" {
		adapter := s.getAdapterForType(dlType, clientIndex)
		if adapter != nil {
			resp, apiErr := adapter.Control(downloadID, "delete", false)
			if apiErr != nil {
				log.Printf("Failed to delete %s %d from TorBox: %v", dlType, downloadID, apiErr)
			} else if resp != nil && !resp.Success {
				log.Printf("Failed to delete %s %d from TorBox: %s", dlType, downloadID, resp.Detail)
			}
		}
	}

	s.store.MarkDeleted(token)
	s.store.DeleteDownloadLink(token)

	s.mu.Lock()
	delete(s.downloads, token)
	s.mu.Unlock()

	return nil
}

type RemoveDownloadsRequest struct {
	Token  string   `json:"token,omitempty"`
	Tokens []string `json:"tokens,omitempty"`
}

type FailedDownloadItem struct {
	Token string `json:"token"`
	Error string `json:"error"`
}

func (s *Server) handleRemoveDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}
	isAdmin := s.IsAdmin(userID)

	var req RemoveDownloadsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	tokens := req.Tokens
	if len(tokens) == 0 && req.Token != "" {
		tokens = []string{req.Token}
	}

	if len(tokens) == 0 {
		jsonError(w, http.StatusBadRequest, "Field 'token' or 'tokens' is required")
		return
	}

	// Single token request
	if len(tokens) == 1 && req.Token != "" {
		if err := s.removeSingleDownload(req.Token, userID, isAdmin); err != nil {
			jsonError(w, http.StatusNotFound, "Download not found or you don't have permission")
			return
		}
		jsonOK(w, map[string]interface{}{
			"message": "Download removed",
			"deleted": []string{req.Token},
		})
		return
	}

	// Multi tokens request
	var deleted []string
	var failed []FailedDownloadItem

	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if err := s.removeSingleDownload(token, userID, isAdmin); err != nil {
			failed = append(failed, FailedDownloadItem{Token: token, Error: err.Error()})
		} else {
			deleted = append(deleted, token)
		}
	}

	jsonOK(w, map[string]interface{}{
		"deleted": deleted,
		"failed":  failed,
		"count":   len(deleted),
		"message": fmt.Sprintf("%d download(s) removed", len(deleted)),
	})
}

func (s *Server) handleRemoveDownloads(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}
	isAdmin := s.IsAdmin(userID)

	var req RemoveDownloadsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	tokens := req.Tokens
	if len(tokens) == 0 && req.Token != "" {
		tokens = []string{req.Token}
	}

	if len(tokens) == 0 {
		jsonError(w, http.StatusBadRequest, "Field 'tokens' is required")
		return
	}

	var deleted []string
	var failed []FailedDownloadItem

	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if err := s.removeSingleDownload(token, userID, isAdmin); err != nil {
			failed = append(failed, FailedDownloadItem{Token: token, Error: err.Error()})
		} else {
			deleted = append(deleted, token)
		}
	}

	jsonOK(w, map[string]interface{}{
		"deleted": deleted,
		"failed":  failed,
		"count":   len(deleted),
		"message": fmt.Sprintf("%d download(s) removed", len(deleted)),
	})
}

func (s *Server) handleRegenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}
	isAdmin := s.IsAdmin(userID)

	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Token == "" {
		jsonError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	downloadType, oldLinkToken, downloadID, clientIndex, err := s.store.FindDownloadForRegenerate(req.Token, userID, isAdmin)
	if err != nil {
		jsonError(w, http.StatusNotFound, "File not found or you don't have permission")
		return
	}

	newLinkToken := generateToken()

	if err := s.store.RegenerateLink(oldLinkToken, newLinkToken, downloadType, downloadID, clientIndex, req.Token, userID, isAdmin); err != nil {
		jsonError(w, http.StatusInternalServerError, "Failed to regenerate link")
		return
	}

	s.mu.Lock()
	delete(s.downloads, oldLinkToken)
	s.downloads[newLinkToken] = &DownloadEntry{
		Type:        downloadType,
		ID:          downloadID,
		ClientIndex: clientIndex,
	}
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":        true,
		"new_link_token": newLinkToken,
	})
}

func (s *Server) handleQueueStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	status := s.downloadManager.Status()
	jsonOK(w, map[string]interface{}{
		"total_capacity":         status.TotalCapacity,
		"active_jobs":            status.ActiveJobs,
		"queued_jobs":            status.QueuedJobs,
		"available_slots":        status.TotalCapacity - status.ActiveJobs,
		"global_bandwidth_limit": status.GlobalBandwidthLimit,
		"global_bandwidth_used":  status.GlobalBandwidthUsed,
	})
}

// ─── Tokens ───

func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handleTokensList(w, r)
	case http.MethodPost:
		s.handleTokensCreate(w, r)
	default:
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (s *Server) handleTokensList(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	tokens, err := s.store.ListAPITokens(userID)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "Database error")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tokens)
}

func (s *Server) handleTokensCreate(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		jsonError(w, http.StatusBadRequest, "Token name is required")
		return
	}

	name := strings.TrimSpace(req.Name)
	if len(name) > 64 {
		name = name[:64]
	}

	if s.store.CountAPITokens(userID) >= 10 {
		jsonError(w, http.StatusBadRequest, "Maximum of 10 API tokens per user")
		return
	}

	token := generateAPIToken()
	if err := s.store.CreateAPIToken(token, userID, name); err != nil {
		log.Printf("Failed to create API token: %v", err)
		jsonError(w, http.StatusInternalServerError, "Failed to create token")
		return
	}

	log.Printf("API token created for user %s: %s (%s)", userID, name, token[:12]+"...")

	jsonOK(w, map[string]string{
		"token": token,
		"name":  name,
	})
}

func (s *Server) handleTokenRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Token == "" {
		jsonError(w, http.StatusBadRequest, "Token is required")
		return
	}

	isMasked := strings.HasSuffix(req.Token, "...")
	result, err := s.store.RevokeAPIToken(req.Token, userID, isMasked)
	if err != nil || result == 0 {
		jsonError(w, http.StatusNotFound, "Token not found")
		return
	}

	log.Printf("API token revoked for user %s", userID)
	jsonOK(w, map[string]string{"message": "Token revoked"})
}

// ─── User Profile & FTP ───

func (s *Server) handleUserProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	total := s.store.GetUserTotalSize(userID)
	monthly := s.store.GetUserMonthlySize(userID)

	host, username, password, _ := s.store.GetFTPConfig(userID)

	jsonOK(w, map[string]interface{}{
		"total_downloaded":        total,
		"monthly_downloaded":      monthly,
		"ftp_host":                host,
		"ftp_username":            username,
		"has_ftp_password":        password != "",
		"search_default_language": s.store.GetSetting("search_default_language", "all"),
	})
}

func (s *Server) handleUserFtp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Host     string `json:"host"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON")
		return
	}

	if req.Password == "" || isSecretMasked(req.Password) {
		_, _, existingPassword, _ := s.store.GetFTPConfig(userID)
		req.Password = existingPassword
	}

	if err := s.store.SaveFTPConfig(userID, req.Host, req.Username, req.Password); err != nil {
		jsonError(w, http.StatusInternalServerError, "Failed to save FTP config")
		return
	}

	jsonOK(w, map[string]string{"message": "FTP settings saved"})
}

func (s *Server) handleFtpSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Token  string `json:"token"`
		FileID *int   `json:"file_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON")
		return
	}

	if err := s.SendDownloadToFTP(userID, req.Token, req.FileID); err != nil {
		if strings.Contains(err.Error(), "not found") {
			jsonError(w, http.StatusNotFound, err.Error())
			return
		}
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonOK(w, map[string]string{"message": "FTP upload started in background"})
}

// SendDownloadToFTP streams a completed download directly to user's configured FTP server
func (s *Server) SendDownloadToFTP(userID, token string, fileID *int) error {
	dlType, name, downloadID, clientIndex, err := s.store.FindDownloadForFTP(token, userID)
	if err != nil {
		return fmt.Errorf("download not found")
	}

	host, username, password, err := s.store.GetFTPConfig(userID)
	if err != nil || host == "" {
		return fmt.Errorf("FTP is not configured")
	}

	fid := -1
	if fileID != nil {
		fid = *fileID
	}

	job := &QueuedFTPJob{
		userID:       userID,
		Filename:     name,
		Host:         host,
		Username:     username,
		Password:     password,
		DownloadType: dlType,
		DownloadID:   downloadID,
		FileID:       fid,
		ClientIndex:  clientIndex,
	}
	s.ftpManager.Submit(job)
	return nil
}

// ─── Hosters ───

func (s *Server) getAggregatedHosters() ([]torbox.HosterInfo, error) {
	pool := s.clientPool
	aggregated := make(map[int]*torbox.HosterInfo)

	for i := 0; i < pool.GetClientCount(); i++ {
		client := pool.GetClient(i)
		hosters, err := client.GetHosters()
		if err != nil {
			log.Printf("Failed to fetch hosters from client %d: %v", i, err)
			continue
		}
		for _, h := range hosters {
			if existing, ok := aggregated[h.ID]; ok {
				if existing.DailyLinkLimit == 0 || h.DailyLinkLimit == 0 {
					existing.DailyLinkLimit = 0
				} else {
					existing.DailyLinkLimit += h.DailyLinkLimit
				}
				if existing.DailyBandwidthLimit == 0 || h.DailyBandwidthLimit == 0 {
					existing.DailyBandwidthLimit = 0
				} else {
					existing.DailyBandwidthLimit += h.DailyBandwidthLimit
				}
				existing.DailyLinkUsed += h.DailyLinkUsed
				existing.DailyBandwidthUsed += h.DailyBandwidthUsed
				if h.Status {
					existing.Status = true
				}
			} else {
				clone := h
				aggregated[h.ID] = &clone
			}
		}
	}

	if len(aggregated) == 0 {
		return nil, fmt.Errorf("could not fetch hosters from any TorBox client")
	}

	var result []torbox.HosterInfo
	for _, h := range aggregated {
		result = append(result, *h)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})
	return result, nil
}

func (s *Server) handleHosters(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	hosters, err := s.getAggregatedHosters()
	if err != nil {
		log.Printf("Failed to fetch hosters: %v", err)
		jsonError(w, http.StatusInternalServerError, "Failed to load hosters")
		return
	}

	jsonOK(w, hosters)
}

// maskSecret masks a sensitive token/key to protect it from being exposed in plain text.
func maskSecret(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	if len(token) <= 8 {
		return "••••••••"
	}
	return token[:4] + strings.Repeat("•", len(token)-8) + token[len(token)-4:]
}

// isSecretMasked checks if a submitted token is a masked placeholder (should not overwrite existing secret).
func isSecretMasked(token string) bool {
	return strings.Contains(token, "•") || strings.Contains(token, "*")
}

func (s *Server) handleUserCloud(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	if r.Method == http.MethodGet {
		config, err := s.store.GetCloudConfig(userID)
		if err != nil {
			jsonError(w, http.StatusInternalServerError, "Database error")
			return
		}
		jsonOK(w, map[string]string{
			"google":     maskSecret(config.Google),
			"dropbox":    maskSecret(config.Dropbox),
			"onedrive":   maskSecret(config.OneDrive),
			"gofile":     maskSecret(config.Gofile),
			"onefichier": maskSecret(config.Onefichier),
			"pixeldrain": maskSecret(config.Pixeldrain),
		})
		return
	}

	if r.Method == http.MethodPost {
		var req CloudConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonError(w, http.StatusBadRequest, "Invalid JSON")
			return
		}

		existing, err := s.store.GetCloudConfig(userID)
		if err != nil {
			log.Printf("Failed to read existing cloud config for user %s: %v", userID, err)
			jsonError(w, http.StatusInternalServerError, "Failed to read existing cloud config")
			return
		}
		if req.Google == "" || isSecretMasked(req.Google) {
			req.Google = existing.Google
		}
		if req.Dropbox == "" || isSecretMasked(req.Dropbox) {
			req.Dropbox = existing.Dropbox
		}
		if req.OneDrive == "" || isSecretMasked(req.OneDrive) {
			req.OneDrive = existing.OneDrive
		}
		if req.Gofile == "" || isSecretMasked(req.Gofile) {
			req.Gofile = existing.Gofile
		}
		if req.Onefichier == "" || isSecretMasked(req.Onefichier) {
			req.Onefichier = existing.Onefichier
		}
		if req.Pixeldrain == "" || isSecretMasked(req.Pixeldrain) {
			req.Pixeldrain = existing.Pixeldrain
		}

		if err := s.store.SaveCloudConfig(userID, req); err != nil {
			jsonError(w, http.StatusInternalServerError, "Failed to save cloud config")
			return
		}

		jsonOK(w, map[string]string{"message": "Cloud configurations updated"})
		return
	}

	jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
}

// SendDownloadToCloud uploads a user's download (or a specific file inside it) to a configured cloud provider.
func (s *Server) SendDownloadToCloud(userID, provider, historyToken string, targetFileID int, reqZip bool, extra map[string]interface{}) (int, *torbox.APIResponse, error) {
	if provider == "" || strings.Contains(provider, "/") {
		return http.StatusBadRequest, nil, fmt.Errorf("Invalid provider")
	}

	validProviders := map[string]string{
		"googledrive": "google_token",
		"dropbox":     "dropbox_token",
		"onedrive":    "onedrive_token",
		"gofile":      "gofile_token",
		"1fichier":    "onefichier_token",
		"pixeldrain":  "pixeldrain_token",
	}

	dbField, valid := validProviders[provider]
	if !valid {
		return http.StatusBadRequest, nil, fmt.Errorf("Unsupported provider")
	}

	token, err := s.store.GetCloudProviderToken(userID, dbField)
	if err != nil || token == "" {
		return http.StatusForbidden, nil, fmt.Errorf("API token for this provider is not configured. Please set it in your Profile.")
	}

	if historyToken == "" {
		return http.StatusBadRequest, nil, fmt.Errorf("token is required")
	}

	dlType, downloadID, clientIndex, _, err := s.store.FindDownloadForExport(historyToken, userID)
	if err != nil {
		return http.StatusNotFound, nil, fmt.Errorf("Download not found")
	}

	req := make(map[string]interface{}, len(extra)+4)
	for k, v := range extra {
		req[k] = v
	}
	delete(req, "token")
	req[dbField] = token
	req["id"] = downloadID
	if dlType == "webdl" {
		req["type"] = "webdownload"
	} else {
		req["type"] = dlType
	}

	client := s.clientPool.GetClient(clientIndex)
	adapter := s.getAdapterForType(dlType, clientIndex)
	info, _ := adapter.GetInfo(downloadID)

	isSingleArchive := false
	if info != nil && len(info.Files) == 1 {
		singleFileName := strings.ToLower(info.Files[0].Name)
		isSingleArchive = strings.HasSuffix(singleFileName, ".zip") ||
			strings.HasSuffix(singleFileName, ".rar") ||
			strings.HasSuffix(singleFileName, ".7z") ||
			strings.HasSuffix(singleFileName, ".tar") ||
			strings.HasSuffix(singleFileName, ".gz") ||
			strings.HasSuffix(singleFileName, ".bz2") ||
			strings.HasSuffix(singleFileName, ".xz")
	}

	var resp *torbox.APIResponse
	if targetFileID >= 0 {
		req["file_id"] = targetFileID
		req["zip"] = false
		resp, err = client.UploadToCloud(provider, req)
	} else if isSingleArchive {
		if len(info.Files) > 0 {
			req["file_id"] = info.Files[0].ID
		}
		req["zip"] = false
		resp, err = client.UploadToCloud(provider, req)
	} else if reqZip {
		req["zip"] = true
		delete(req, "file_id")
		resp, err = client.UploadToCloud(provider, req)
	} else if info != nil && len(info.Files) > 1 {
		var lastResp *torbox.APIResponse
		var lastErr error
		successCount := 0

		for _, f := range info.Files {
			fileReq := make(map[string]interface{}, len(req)+2)
			for k, v := range req {
				fileReq[k] = v
			}
			fileReq["file_id"] = f.ID
			fileReq["zip"] = false
			r, errUpload := client.UploadToCloud(provider, fileReq)
			if errUpload != nil {
				lastErr = errUpload
			} else if r != nil {
				lastResp = r
				if r.Success {
					successCount++
				}
			}
		}

		if successCount > 0 {
			resp = &torbox.APIResponse{
				Success: true,
				Detail:  fmt.Sprintf("Successfully dispatched %d files to %s", successCount, provider),
			}
		} else if lastResp != nil {
			resp = lastResp
		} else if lastErr != nil {
			return http.StatusInternalServerError, nil, lastErr
		}
	} else if info != nil && len(info.Files) == 1 {
		req["file_id"] = info.Files[0].ID
		req["zip"] = false
		resp, err = client.UploadToCloud(provider, req)
	} else {
		delete(req, "file_id")
		req["zip"] = false
		resp, err = client.UploadToCloud(provider, req)
	}

	if err != nil {
		log.Printf("[Cloud] Request to Torbox failed: %v", err)
		return http.StatusInternalServerError, nil, err
	}

	if resp != nil && !resp.Success {
		log.Printf("[Cloud] Torbox rejected %s upload: %s (error: %s)", provider, resp.Detail, resp.Error)
	} else {
		log.Printf("[Cloud] Successfully requested %s upload", provider)
	}

	return http.StatusOK, resp, nil
}

func (s *Server) handleIntegration(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	provider := strings.TrimPrefix(r.URL.Path, "/api/v1/relay/integration/")
	provider = strings.TrimPrefix(provider, "/v1/integration/")

	var req map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON")
		return
	}

	historyToken, _ := req["token"].(string)

	targetFileID := -1
	if rawFileID, hasFileID := req["file_id"]; hasFileID && rawFileID != nil {
		switch v := rawFileID.(type) {
		case float64:
			targetFileID = int(v)
		case int:
			targetFileID = v
		case string:
			targetFileID, _ = strconv.Atoi(v)
		}
	}
	reqZip, _ := req["zip"].(bool)

	statusCode, resp, err := s.SendDownloadToCloud(userID, provider, historyToken, targetFileID, reqZip, req)
	if err != nil {
		if statusCode >= http.StatusInternalServerError {
			log.Printf("[Cloud] Internal error for provider %s: %v", provider, err)
			jsonError(w, statusCode, "Cloud integration request failed")
			return
		}
		jsonError(w, statusCode, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// ─── Magnet / Export ───

func (s *Server) handleMagnetToFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Magnet string `json:"magnet"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Magnet == "" {
		jsonError(w, http.StatusBadRequest, "Field 'magnet' is required")
		return
	}

	client := s.clientPool.GetCurrentClient()
	resp, err := client.MagnetToFile(req.Magnet)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "TorBox API error")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
		return
	}

	cd := resp.Header.Get("Content-Disposition")
	if cd != "" {
		w.Header().Set("Content-Disposition", cd)
	} else {
		w.Header().Set("Content-Disposition", "attachment; filename=\"export.torrent\"")
	}
	w.Header().Set("Content-Type", "application/x-bittorrent")
	io.Copy(w, resp.Body)
}

func (s *Server) handleExportData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	token := r.URL.Query().Get("token")
	exportType := r.URL.Query().Get("type")

	if token == "" || (exportType != "magnet" && exportType != "file") {
		jsonError(w, http.StatusBadRequest, "Missing token or invalid type (must be 'magnet' or 'file')")
		return
	}

	dlType, downloadID, clientIndex, sourceURL, err := s.store.FindDownloadForExport(token, userID)
	if err != nil {
		jsonError(w, http.StatusNotFound, "Download not found or you don't have permission")
		return
	}

	if dlType != "torrent" {
		jsonError(w, http.StatusBadRequest, "Export data is only available for torrents")
		return
	}

	if exportType == "magnet" {
		if sourceURL != "" && strings.HasPrefix(sourceURL, "magnet:") {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": true,
				"data":    sourceURL,
			})
			return
		}

		client := s.clientPool.GetClient(clientIndex)
		if client != nil {
			resp, err := client.ExportData(downloadID, "magnet")
			if err == nil && resp != nil && resp.StatusCode == http.StatusOK {
				defer resp.Body.Close()
				bodyBytes, _ := io.ReadAll(resp.Body)
				magnetStr := strings.TrimSpace(string(bodyBytes))
				if strings.HasPrefix(magnetStr, "magnet:") {
					s.store.UpdateHistorySourceURL(token, magnetStr)
					w.Header().Set("Content-Type", "application/json")
					json.NewEncoder(w).Encode(map[string]interface{}{
						"success": true,
						"data":    magnetStr,
					})
					return
				}
			}

			info, err := client.GetTorrentInfo(downloadID)
			if err == nil && info != nil && info.Hash != "" {
				magnetStr := fmt.Sprintf("magnet:?xt=urn:btih:%s&dn=%s", info.Hash, url.QueryEscape(info.Name))
				s.store.UpdateHistorySourceURL(token, magnetStr)
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]interface{}{
					"success": true,
					"data":    magnetStr,
				})
				return
			}
		}

		if sourceURL != "" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": true,
				"data":    sourceURL,
			})
			return
		}

		jsonError(w, http.StatusNotFound, "Magnet link not available for this record")
		return
	}

	// exportType == "file" (.torrent file export)
	client := s.clientPool.GetClient(clientIndex)
	var resp *http.Response

	if sourceURL != "" {
		resp, err = client.MagnetToFile(sourceURL)
	} else {
		resp, err = client.ExportData(downloadID, "file")
	}

	if err != nil {
		jsonError(w, http.StatusInternalServerError, "Failed to communicate with TorBox API")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
		return
	}

	torrentFileName := "download.torrent"
	if client != nil {
		if info, err := client.GetTorrentInfo(downloadID); err == nil && info != nil && info.Name != "" {
			cleanName := strings.ReplaceAll(info.Name, "/", "_")
			cleanName = strings.ReplaceAll(cleanName, "\\", "_")
			if !strings.HasSuffix(strings.ToLower(cleanName), ".torrent") {
				cleanName += ".torrent"
			}
			torrentFileName = cleanName
		}
	}

	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", torrentFileName))
	w.Header().Set("Content-Type", "application/x-bittorrent")
	io.Copy(w, resp.Body)
}

// ─── Admin Handlers ───

func (s *Server) handleAdminHistory(w http.ResponseWriter, r *http.Request) {
	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	items, err := s.store.GetAdminHistory()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "Database error")
		return
	}

	type AdminHistoryItem struct {
		UserID      string    `json:"user_id"`
		Username    string    `json:"username"`
		Avatar      string    `json:"avatar"`
		Token       string    `json:"token"`
		LinkToken   string    `json:"link_token"`
		Name        string    `json:"name"`
		Type        string    `json:"type"`
		Size        int64     `json:"size"`
		CreatedAt   time.Time `json:"created_at"`
		BrowseURL   string    `json:"browse_url"`
		DownloadURL string    `json:"download_url"`
		ZipURL      string    `json:"zip_url"`
	}

	var result []AdminHistoryItem
	for _, item := range items {
		activeToken := item.Token
		if item.LinkToken != "" {
			activeToken = item.LinkToken
		}
		browseURL := fmt.Sprintf("/browser/%s", activeToken)
		downloadURL := fmt.Sprintf("%s/dl/%s", s.baseURL, activeToken)
		zipURL := fmt.Sprintf("%s/dl/%s?zip=true", s.baseURL, activeToken)
		result = append(result, AdminHistoryItem{
			UserID:      item.UserID,
			Username:    item.Username,
			Avatar:      item.Avatar,
			Token:       activeToken,
			LinkToken:   item.LinkToken,
			Name:        item.Name,
			Type:        item.Type,
			Size:        item.Size,
			CreatedAt:   item.CreatedAt,
			BrowseURL:   browseURL,
			DownloadURL: downloadURL,
			ZipURL:      zipURL,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func (s *Server) handleAdminAccessGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	whitelistEnabled, blacklistEnabled := s.store.GetAccessSettings()

	users, err := s.store.ListAccessUsers()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "Database error")
		return
	}

	jsonOK(w, map[string]interface{}{
		"whitelist_enabled": whitelistEnabled == "true",
		"blacklist_enabled": blacklistEnabled == "true",
		"users":             users,
	})
}

func (s *Server) handleAdminAccessCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	targetID := r.URL.Query().Get("user_id")
	if targetID == "" {
		jsonError(w, http.StatusBadRequest, "Missing user_id query parameter")
		return
	}

	accessType := s.store.GetAccessType(targetID)
	jsonOK(w, map[string]interface{}{
		"user_id": targetID,
		"status":  accessType,
	})
}

func (s *Server) handleAdminAccessToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	var req struct {
		ListType string `json:"list_type"`
		Enabled  bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.ListType != "whitelist" && req.ListType != "blacklist") {
		jsonError(w, http.StatusBadRequest, "Invalid payload. Required: list_type, enabled")
		return
	}

	s.store.ToggleAccessList(req.ListType, req.Enabled)
	val := "false"
	if req.Enabled {
		val = "true"
	}
	jsonOK(w, map[string]string{"message": req.ListType + " set to " + val})
}

func (s *Server) handleAdminAccessAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	adminID, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	var req struct {
		UserID string `json:"user_id"`
		Type   string `json:"type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UserID == "" || (req.Type != "whitelist" && req.Type != "blacklist") {
		jsonError(w, http.StatusBadRequest, "Invalid payload. Required: user_id, type (whitelist or blacklist)")
		return
	}

	adminName, _ := s.getUserDetails(adminID)

	// Fetch target user details from Discord
	targetUsername := ""
	targetAvatar := ""
	if s.discordBotToken != "" {
		reqUser, err := http.NewRequest("GET", "https://discord.com/api/v10/users/"+req.UserID, nil)
		if err == nil {
			reqUser.Header.Set("Authorization", "Bot "+s.discordBotToken)
			client := &http.Client{Timeout: 5 * time.Second}
			respUser, err := client.Do(reqUser)
			if err == nil {
				defer respUser.Body.Close()
				if respUser.StatusCode == http.StatusOK {
					var userRes struct {
						Username string `json:"username"`
						Avatar   string `json:"avatar"`
					}
					if err := json.NewDecoder(respUser.Body).Decode(&userRes); err == nil {
						targetUsername = userRes.Username
						if userRes.Avatar != "" {
							targetAvatar = fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png", req.UserID, userRes.Avatar)
						}
					}
				}
			}
		}
	}

	targetUserID, err := s.store.GetOrCreateUser("discord", req.UserID, targetUsername, targetAvatar)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "Database error creating user")
		return
	}

	if err := s.store.AddToAccessList(targetUserID, req.Type, adminName); err != nil {
		jsonError(w, http.StatusInternalServerError, "Database error adding to access list")
		return
	}

	jsonOK(w, map[string]string{"message": "User added to " + req.Type})
}

func (s *Server) handleAdminAccessRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	var req struct {
		UserID string `json:"user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UserID == "" {
		jsonError(w, http.StatusBadRequest, "Invalid payload. Required: user_id")
		return
	}

	targetUserID, err := s.store.GetUserByProvider("discord", req.UserID)
	if err == nil && targetUserID != "" {
		s.store.RemoveFromAccessList(targetUserID)
	}
	jsonOK(w, map[string]string{"message": "User removed from access list"})
}

func (s *Server) handleAdminUserProfile(w http.ResponseWriter, r *http.Request) {
	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	targetDiscordID := r.URL.Query().Get("user_id")
	if targetDiscordID == "" {
		jsonError(w, http.StatusBadRequest, "Missing user_id")
		return
	}

	accessType := s.store.GetAccessType(targetDiscordID)
	username, avatar := s.store.GetUserProfile(targetDiscordID)
	history, totalSize, totalDownloads, err := s.store.GetAdminUserHistory(targetDiscordID)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "Database error")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"user_id":         targetDiscordID,
		"username":        username,
		"avatar":          avatar,
		"access_type":     accessType,
		"total_downloads": totalDownloads,
		"total_size":      totalSize,
		"monthly_size":    s.store.GetUserMonthlySize(targetDiscordID),
		"history":         history,
	})
}

// ─── Admin Settings ───

func (s *Server) handleAdminSettingsGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	keys := s.clientPool.GetKeys()
	maskedKeys := make([]string, len(keys))
	for i, k := range keys {
		if len(k) > 8 {
			maskedKeys[i] = k[:4] + "..." + k[len(k)-4:]
		} else {
			maskedKeys[i] = "..."
		}
	}

	guildRolesMap := s.store.GetGuildRolesWhitelist()
	guildsInfo := s.store.GetDiscordGuilds()
	for guildID := range guildRolesMap {
		if _, exists := guildsInfo[guildID]; !exists {
			g := s.resolveGuild(guildID)
			if g.Name != "" {
				guildsInfo[guildID] = g
			}
		}
	}

	jsonOK(w, map[string]interface{}{
		"cache_only":                   s.store.GetSetting("cache_only", "false") == "true",
		"public_api_enabled":           s.store.GetSetting("public_api_enabled", "true") == "true",
		"user_gb_limit":                s.store.GetSetting("user_gb_limit", "0"),
		"admin_api_enabled":            s.adminAPIEnabled,
		"proxy_mode":                   s.proxyMode,
		"search_enabled":               s.store.GetSetting("search_enabled", "true") == "true",
		"public_api_delay_ms":          s.store.GetSetting("public_api_delay_ms", "0"),
		"torbox_keys":                  maskedKeys,
		"aiostreams_url":               s.store.GetSetting("aiostreams_url", "https://aiostreamsfortheweebs.midnightignite.me"),
		"aiostreams_uuid":              s.store.GetSetting("aiostreams_uuid", ""),
		"aiostreams_password":          s.store.GetSetting("aiostreams_password", ""),
		"tmdb_api_key":                 s.store.GetSetting("tmdb_api_key", ""),
		"igdb_client_id":               s.store.GetSetting("igdb_client_id", ""),
		"igdb_client_secret":           s.store.GetSetting("igdb_client_secret", ""),
		"flaresolverr_url":             s.getFlareSolverrURL(),
		"game_sources":                 s.store.GetSetting("game_sources", `["https://hydralinks.cloud/sources/onlinefix.json","https://hydralinks.cloud/sources/fitgirl.json","https://hydralinks.cloud/sources/dodi.json","https://hydralinks.cloud/sources/steamrip.json","https://raw.githubusercontent.com/ertila007/ErtilaRepo.json/main/ErtilaRepo.json"]`),
		"search_default_language":      s.store.GetSetting("search_default_language", "all"),
		"remove_from_torbox_on_delete": s.store.GetSetting("remove_from_torbox_on_delete", "true") == "true",
		"max_concurrent_per_user":      s.store.GetSetting("max_concurrent_per_user", "0"),
		"stale_download_timeout_hours": s.store.GetSetting("stale_download_timeout_hours", "24"),
		"whitelist_guild_roles":        s.store.GetSetting("whitelist_guild_roles", "{}"),
		"guilds_info":                  guildsInfo,
	})
}

func (s *Server) resolveGuild(guildID string) DiscordGuildInfo {
	if guildID == "" {
		return DiscordGuildInfo{}
	}
	if g, found := s.store.GetDiscordGuild(guildID); found && g.Name != "" {
		return g
	}

	client := &http.Client{Timeout: 4 * time.Second}

	// 1. Try bot token if available
	if s.discordBotToken != "" {
		req, _ := http.NewRequest("GET", "https://discord.com/api/v10/guilds/"+guildID, nil)
		req.Header.Set("Authorization", "Bot "+s.discordBotToken)
		resp, err := client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var res struct {
					ID   string `json:"id"`
					Name string `json:"name"`
					Icon string `json:"icon"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&res); err == nil && res.Name != "" {
					s.store.SaveDiscordGuild(res.ID, res.Name, res.Icon)
					iconURL := ""
					if res.Icon != "" {
						ext := "png"
						if strings.HasPrefix(res.Icon, "a_") {
							ext = "gif"
						}
						iconURL = fmt.Sprintf("https://cdn.discordapp.com/icons/%s/%s.%s", res.ID, res.Icon, ext)
					}
					return DiscordGuildInfo{
						ID:      res.ID,
						Name:    res.Name,
						Icon:    res.Icon,
						IconURL: iconURL,
					}
				}
			}
		}
	}

	// 2. Try public preview
	reqPreview, _ := http.NewRequest("GET", "https://discord.com/api/v10/guilds/"+guildID+"/preview", nil)
	respPreview, errPreview := client.Do(reqPreview)
	if errPreview == nil {
		defer respPreview.Body.Close()
		if respPreview.StatusCode == http.StatusOK {
			var res struct {
				ID   string `json:"id"`
				Name string `json:"name"`
				Icon string `json:"icon"`
			}
			if err := json.NewDecoder(respPreview.Body).Decode(&res); err == nil && res.Name != "" {
				s.store.SaveDiscordGuild(res.ID, res.Name, res.Icon)
				iconURL := ""
				if res.Icon != "" {
					ext := "png"
					if strings.HasPrefix(res.Icon, "a_") {
						ext = "gif"
					}
					iconURL = fmt.Sprintf("https://cdn.discordapp.com/icons/%s/%s.%s", res.ID, res.Icon, ext)
				}
				return DiscordGuildInfo{
					ID:      res.ID,
					Name:    res.Name,
					Icon:    res.Icon,
					IconURL: iconURL,
				}
			}
		}
	}

	return DiscordGuildInfo{ID: guildID}
}

func (s *Server) handleAdminDiscordGuild(w http.ResponseWriter, r *http.Request) {
	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	guildID := r.URL.Query().Get("guild_id")
	if guildID == "" {
		jsonError(w, http.StatusBadRequest, "guild_id parameter is required")
		return
	}

	info := s.resolveGuild(guildID)
	jsonOK(w, info)
}

func (s *Server) handleAdminSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	var req struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Key == "" {
		jsonError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	allowedKeys := map[string]bool{
		"cache_only": true, "public_api_enabled": true, "user_gb_limit": true,
		"search_enabled": true, "public_api_delay_ms": true,
		"aiostreams_url": true, "aiostreams_uuid": true, "aiostreams_password": true,
		"tmdb_api_key": true, "search_default_language": true,
		"igdb_client_id": true, "igdb_client_secret": true, "game_sources": true,
		"flaresolverr_url":             true,
		"remove_from_torbox_on_delete": true, "max_concurrent_per_user": true,
		"stale_download_timeout_hours": true,
		"whitelist_guild_roles":        true,
	}

	if !allowedKeys[req.Key] {
		jsonError(w, http.StatusBadRequest, "Invalid setting key")
		return
	}

	if err := s.store.SetSetting(req.Key, req.Value); err != nil {
		jsonError(w, http.StatusInternalServerError, "Failed to save setting")
		return
	}

	jsonOK(w, map[string]string{"message": "Setting updated"})
}

func (s *Server) handleAdminTorboxKeys(w http.ResponseWriter, r *http.Request) {
	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	if r.Method == http.MethodGet {
		keys := s.clientPool.GetKeys()
		type keyEntry struct {
			Index      int    `json:"index"`
			KeyPreview string `json:"key_preview"`
			Status     string `json:"status"`
			Plan       string `json:"plan,omitempty"`
			Error      string `json:"error,omitempty"`
		}
		result := make([]keyEntry, len(keys))
		var wg sync.WaitGroup
		for i, k := range keys {
			wg.Add(1)
			go func(idx int, key string) {
				defer wg.Done()
				preview := "••••••••"
				if len(key) > 8 {
					preview = key[:4] + "..." + key[len(key)-4:]
				}
				client := torbox.NewClient(key)
				info, err := client.GetUserInfo()
				status := "valid"
				planStr := ""
				errMsg := ""
				if err != nil {
					status = "invalid"
					errMsg = err.Error()
					if strings.Contains(strings.ToLower(errMsg), "deadline") || strings.Contains(strings.ToLower(errMsg), "timeout") {
						status = "unreachable"
					}
				} else if info != nil {
					switch info.Plan {
					case 1:
						planStr = "Essential"
					case 2:
						planStr = "Pro"
					case 3:
						planStr = "Standard"
					default:
						planStr = "Free"
					}
				}
				result[idx] = keyEntry{
					Index:      idx,
					KeyPreview: preview,
					Status:     status,
					Plan:       planStr,
					Error:      errMsg,
				}
			}(i, k)
		}
		wg.Wait()
		jsonOK(w, result)
		return
	}

	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		Action string `json:"action"`
		Key    string `json:"key"`
		Index  *int   `json:"index"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	currentKeys := s.clientPool.GetKeys()

	if req.Action == "add" || (req.Action == "" && req.Key != "" && req.Index == nil) {
		newKey := strings.TrimSpace(req.Key)
		if newKey == "" {
			jsonError(w, http.StatusBadRequest, "Key is required")
			return
		}
		testClient := torbox.NewClient(newKey)
		info, err := testClient.GetUserInfo()
		if err != nil {
			log.Printf("TorBox API key validation failed: %v", err)
			jsonError(w, http.StatusBadRequest, "Invalid TorBox API key")
			return
		}
		currentKeys = append(currentKeys, newKey)
		if info != nil {
			log.Printf("Added valid TorBox API key (Plan: %d)", info.Plan)
		}
	} else if req.Action == "remove" || req.Action == "delete" || r.Method == http.MethodDelete || req.Index != nil {
		idx := -1
		if req.Index != nil {
			idx = *req.Index
		}
		if idx < 0 || idx >= len(currentKeys) {
			jsonError(w, http.StatusBadRequest, "Invalid index")
			return
		}
		if len(currentKeys) <= 1 {
			jsonError(w, http.StatusBadRequest, "Cannot remove the last API key")
			return
		}
		currentKeys = append(currentKeys[:idx], currentKeys[idx+1:]...)
	} else {
		jsonError(w, http.StatusBadRequest, "Invalid action")
		return
	}

	keysStr := strings.Join(currentKeys, ",")
	if err := s.store.SetEncryptedSetting("torbox_api_keys", keysStr); err != nil {
		jsonError(w, http.StatusInternalServerError, "Failed to encrypt and save to database")
		return
	}

	s.clientPool.UpdateKeys(currentKeys)
	jsonOK(w, map[string]string{"message": "Keys updated successfully"})
}

// ─── Global Announcements ───

func (s *Server) handleAnnouncementsGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	_, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	announcements := s.store.GetGlobalAnnouncements()
	jsonOK(w, announcements)
}

func (s *Server) handleAdminAnnouncementsAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	var req struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		jsonError(w, http.StatusBadRequest, "Message cannot be empty")
		return
	}

	s.store.AddGlobalAnnouncement(req.Message)
	jsonOK(w, map[string]string{"message": "Announcement added successfully"})
}

func (s *Server) handleAdminAnnouncementsRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.ID == "" {
		jsonError(w, http.StatusBadRequest, "ID is required")
		return
	}

	s.store.RemoveGlobalAnnouncement(req.ID)
	jsonOK(w, map[string]string{"message": "Announcement removed"})
}

func (s *Server) handleAdminAnnouncementsClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	_, ok := s.resolveAdmin(w, r)
	if !ok {
		return
	}

	s.store.ClearGlobalAnnouncements()
	jsonOK(w, map[string]string{"message": "All announcements cleared"})
}

func (s *Server) handleQueueItems(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	filterID := userID
	if s.IsAdmin(userID) {
		queryUser := r.URL.Query().Get("user_id")
		if queryUser != "" {
			filterID = queryUser
		} else {
			filterID = "" // return all
		}
	}

	items := s.downloadManager.GetQueueItems(filterID)
	ftpItems := s.ftpManager.GetQueueItems(filterID)

	// Merge ftp items to the end of the queue
	for _, fItem := range ftpItems {
		fItem.Position = len(items) + 1
		items = append(items, fItem)
	}

	jsonOK(w, items)
}

func (s *Server) handleQueueRemove(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		jsonError(w, http.StatusBadRequest, "Missing queue item ID")
		return
	}

	isAdmin := s.IsAdmin(userID)
	if strings.HasPrefix(id, "ftp_") {
		if !s.ftpManager.Remove(id, userID, isAdmin) {
			jsonError(w, http.StatusForbidden, "Cannot remove this item or item not found")
			return
		}
	} else {
		err := s.downloadManager.RemoveFromQueue(id, userID, isAdmin)
		if err != nil {
			jsonError(w, http.StatusForbidden, err.Error())
			return
		}
	}
	jsonOK(w, map[string]string{"message": "Removed from queue"})
}

func (s *Server) handleQueueMove(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if id == "" {
		jsonError(w, http.StatusBadRequest, "Missing queue item ID")
		return
	}

	var req struct {
		NewPosition int `json:"new_position"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid payload")
		return
	}

	isAdmin := s.IsAdmin(userID)
	if strings.HasPrefix(id, "ftp_") {
		if !s.ftpManager.Move(id, userID, isAdmin, req.NewPosition) {
			jsonError(w, http.StatusForbidden, "Cannot move this item or item not found")
			return
		}
	} else {
		err := s.downloadManager.MoveInQueue(id, userID, isAdmin, req.NewPosition)
		if err != nil {
			jsonError(w, http.StatusForbidden, err.Error())
			return
		}
	}
	jsonOK(w, map[string]string{"message": "Moved in queue"})
}

func (s *Server) handleSpeedtest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := s.resolveUser(w, r)
	if !ok {
		return
	}

	s.apiRateLimitsMu.Lock()
	rateKey := "speedtest:" + userID
	if last, exists := s.apiRateLimits[rateKey]; exists && time.Since(last) < 5*time.Second {
		s.apiRateLimitsMu.Unlock()
		jsonError(w, http.StatusTooManyRequests, "Speedtest rate limit exceeded. Please wait a few seconds.")
		return
	}
	s.apiRateLimits[rateKey] = time.Now()
	s.apiRateLimitsMu.Unlock()

	sizeStr := r.URL.Query().Get("size")
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil || size <= 0 {
		size = 10 * 1024 * 1024 // default 10MB
	}
	if size > 100*1024*1024 {
		size = 100 * 1024 * 1024 // max 100MB
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Content-Disposition", "attachment; filename=\"speedtest.bin\"")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.WriteHeader(http.StatusOK)

	buf := make([]byte, 1024*1024)
	for i := range buf {
		buf[i] = byte(i % 256)
	}

	var written int64 = 0
	for written < size {
		toWrite := int64(len(buf))
		if size-written < toWrite {
			toWrite = size - written
		}
		n, err := w.Write(buf[:toWrite])
		if err != nil {
			break
		}
		written += int64(n)
	}
}
