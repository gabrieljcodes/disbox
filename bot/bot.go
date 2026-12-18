package bot

import (
	"fmt"
	"io"
	"log"
	"relais/proxy"
	"relais/torbox"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	embedColorEmerald = 0x10B981
	embedColorAmber   = 0xD97706
	embedColorNeutral = 0x222228
)

func shortHash(h string) string {
	h = strings.TrimSpace(h)
	if len(h) <= 12 {
		return h
	}
	return h[:6] + "..." + h[len(h)-4:]
}

type Bot struct {
	Session          *discordgo.Session
	torboxClientPool *torbox.ClientPool
	proxyServer      *proxy.Server
	monitor          *Monitor
	commands         []*discordgo.ApplicationCommand
	handlers         map[string]func(s *discordgo.Session, i *discordgo.InteractionCreate)
}

func NewBot(token string, clientPool *torbox.ClientPool, proxyServer *proxy.Server) (*Bot, error) {
	s, err := discordgo.New("Bot " + token)
	if err != nil {
		return nil, fmt.Errorf("failed to create discord session: %w", err)
	}

	bot := &Bot{
		Session:          s,
		torboxClientPool: clientPool,
		proxyServer:      proxyServer,
		handlers:         make(map[string]func(s *discordgo.Session, i *discordgo.InteractionCreate)),
	}

	bot.monitor = NewMonitor(s, clientPool, proxyServer)
	bot.defineCommands()
	bot.defineHandlers()

	return bot, nil
}

func (b *Bot) Start() error {
	b.Session.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		// Only process ApplicationCommand interactions here
		if i.Type == discordgo.InteractionApplicationCommand {
			// Reject direct messages
			if i.Member == nil || i.Member.User == nil {
				s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
					Type: discordgo.InteractionResponseChannelMessageWithSource,
					Data: &discordgo.InteractionResponseData{
						Content: "**relais** — This command can only be used inside a server.",
						Flags:   discordgo.MessageFlagsEphemeral,
					},
				})
				return
			}

			// Check access control
			if isAllowed, reason := b.proxyServer.CheckAccess(i.Member.User.ID); !isAllowed {
				s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
					Type: discordgo.InteractionResponseChannelMessageWithSource,
					Data: &discordgo.InteractionResponseData{
						Content: "**relais · Access Denied** — " + reason,
						Flags:   discordgo.MessageFlagsEphemeral,
					},
				})
				return
			}

			if handler, ok := b.handlers[i.ApplicationCommandData().Name]; ok {
				handler(s, i)
			}
		}
	})

	// Setup component handlers for interactive buttons
	b.setupComponentHandlers()

	if err := b.Session.Open(); err != nil {
		return fmt.Errorf("cannot open the session: %w", err)
	}

	log.Println("Registering commands...")
	registeredCommands, err := b.Session.ApplicationCommandBulkOverwrite(b.Session.State.User.ID, "", b.commands)
	if err != nil {
		return fmt.Errorf("cannot register commands: %w", err)
	}

	log.Println("Registered commands:")
	for _, cmd := range registeredCommands {
		log.Printf("- /%s\n", cmd.Name)
	}

	go b.monitor.Start()

	return nil
}

func (b *Bot) Stop() {
	log.Println("Deregistering commands...")
	b.monitor.Stop()
	b.Session.ApplicationCommandBulkOverwrite(b.Session.State.User.ID, "", []*discordgo.ApplicationCommand{})
	b.Session.Close()
}

func (b *Bot) defineCommands() {
	b.commands = []*discordgo.ApplicationCommand{
		{
			Name:        "add-torrent",
			Description: "Add a new torrent from a magnet link or .torrent file.",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "link",
					Description: "Magnet link of the torrent",
					Required:    false,
				},
				{
					Type:        discordgo.ApplicationCommandOptionAttachment,
					Name:        "file",
					Description: ".torrent file",
					Required:    false,
				},
			},
		},
		{
			Name:        "add-web-download",
			Description: "Add a new web download from a direct link.",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "link",
					Description: "Direct link to the file",
					Required:    true,
				},
			},
		},
		{
			Name:        "list-downloads",
			Description: "List all active downloads (torrents and web downloads).",
		},
		{
			Name:        "torrent-status",
			Description: "Check the status of a specific torrent.",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionInteger,
					Name:        "id",
					Description: "Torrent ID",
					Required:    true,
				},
			},
		},
		{
			Name:        "webdl-status",
			Description: "Check the status of a specific web download.",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionInteger,
					Name:        "id",
					Description: "Web download ID",
					Required:    true,
				},
			},
		},
		{
			Name:        "hosters",
			Description: "List all available file hosters and their status.",
		},
		{
			Name:        "search-hoster",
			Description: "Search for detailed information about a specific hoster.",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "name",
					Description: "Name or domain of the hoster to search",
					Required:    true,
				},
			},
		},
		{
			Name:        "search-media",
			Description: "Search for movies, TV shows, or anime by title.",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "query",
					Description: "Name of the movie, TV show, or anime",
					Required:    true,
				},
			},
		},
		{
			Name:        "search-torrents",
			Description: "Search for torrents by title or name.",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "query",
					Description: "What do you want to download?",
					Required:    true,
				},
			},
		},
		{
			Name:        "dashboard",
			Description: "Get a link to the web dashboard to manage your downloads.",
		},
	}
}

func (b *Bot) defineHandlers() {
	b.handlers["add-torrent"] = b.handleAddTorrent
	b.handlers["add-web-download"] = b.handleAddWebDownload
	b.handlers["list-downloads"] = b.handleListDownloads
	b.handlers["torrent-status"] = b.handleTorrentStatus
	b.handlers["webdl-status"] = b.handleWebDLStatus
	b.handlers["hosters"] = b.handleHosters
	b.handlers["search-hoster"] = b.handleSearchHoster
	b.handlers["search-media"] = b.handleSearchMedia
	b.handlers["search-torrents"] = b.handleSearchTorrents
	b.handlers["dashboard"] = b.handleDashboard
}

func (b *Bot) handleAddTorrent(s *discordgo.Session, i *discordgo.InteractionCreate) {
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})

	options := i.ApplicationCommandData().Options

	// Check GB limit
	if err := b.checkGBLimit(i.Member.User.ID); err != nil {
		b.sendError(s, i, "Storage Limit Reached", err)
		return
	}

	var magnetLink string
	var torrentFile []byte
	var fileName string
	var sourceDescription string

	for _, opt := range options {
		switch opt.Name {
		case "link":
			magnetLink = opt.StringValue()
			sourceDescription = magnetLink
		case "file":
			attachID, ok := opt.Value.(string)
			if !ok {
				b.sendError(s, i, "Error", fmt.Errorf("invalid attachment parameter"))
				return
			}
			attachment, ok := i.ApplicationCommandData().Resolved.Attachments[attachID]
			if !ok || attachment == nil {
				b.sendError(s, i, "Error", fmt.Errorf("attachment not found"))
				return
			}

			if !strings.HasSuffix(strings.ToLower(attachment.Filename), ".torrent") {
				b.sendError(s, i, "Error", fmt.Errorf("the file must have a .torrent extension"))
				return
			}

			resp, err := s.Client.Get(attachment.URL)
			if err != nil {
				b.sendError(s, i, "Error downloading file", err)
				return
			}
			defer resp.Body.Close()

			const maxAttachmentBytes = 15 << 20
			fileData, err := io.ReadAll(io.LimitReader(resp.Body, maxAttachmentBytes+1))
			if err != nil {
				b.sendError(s, i, "Error reading file", err)
				return
			}
			if len(fileData) > maxAttachmentBytes {
				b.sendError(s, i, "Error", fmt.Errorf("the .torrent file exceeds the 15 MB limit"))
				return
			}

			torrentFile = fileData
			fileName = attachment.Filename
			sourceDescription = fmt.Sprintf("File: %s", fileName)
		}
	}

	if magnetLink == "" && len(torrentFile) == 0 {
		b.sendError(s, i, "Error", fmt.Errorf("you must provide either a magnet link OR a .torrent file"))
		return
	}

	var resp *torbox.APIResponse
	var clientIndex int
	var err error

	if len(torrentFile) > 0 {
		resp, clientIndex, err = b.torboxClientPool.AddTorrentFileWithFallback(torrentFile, fileName, b.proxyServer.GetSetting("cache_only", "false") == "true")
	} else {
		resp, clientIndex, err = b.torboxClientPool.AddTorrentWithFallback(magnetLink, b.proxyServer.GetSetting("cache_only", "false") == "true")
	}

	if err != nil {
		if strings.Contains(err.Error(), "all API keys reached active limit") {
			totalKeys := b.torboxClientPool.GetClientCount()
			err = fmt.Errorf("All TorBox API keys (%d/%d) reached active download limit. Wait for an active transfer to finish or check /list-downloads.", totalKeys, totalKeys)
		}
		b.sendAPIResponseAsEmbed(s, i, "Torrent Added", sourceDescription, nil, "", i.Member.User.ID, err, -1)
		return
	}

	if !resp.Success {
		if b.isDownloadNotCachedError(resp) {
			err = fmt.Errorf("Torrent not present in TorBox cache. Disable cache-only mode in the admin panel to allow uncached transfers.")
			b.sendAPIResponseAsEmbed(s, i, "Torrent Added", sourceDescription, nil, "", i.Member.User.ID, err, clientIndex)
		} else if b.isDownloadTooLargeError(resp) {
			err = fmt.Errorf("File exceeds plan size limit: %s", resp.Detail)
			b.sendAPIResponseAsEmbed(s, i, "Torrent Added", sourceDescription, nil, "", i.Member.User.ID, err, clientIndex)
		} else {
			b.sendAPIResponseAsEmbed(s, i, "Torrent Added", sourceDescription, resp, "", i.Member.User.ID, nil, clientIndex)
		}
		return
	}

	data, ok := resp.Data.(map[string]interface{})
	if !ok {
		err = fmt.Errorf("failed to parse API response data")
		b.sendAPIResponseAsEmbed(s, i, "Add Torrent", sourceDescription, nil, "", i.Member.User.ID, err, clientIndex)
		return
	}

	torrentID, ok := data["torrent_id"].(float64)
	if !ok {
		err = fmt.Errorf("failed to parse torrent_id from API response")
		b.sendAPIResponseAsEmbed(s, i, "Add Torrent", sourceDescription, nil, "", i.Member.User.ID, err, clientIndex)
		return
	}

	var size int64 = 0
	name, _ := data["name"].(string)
	if name == "" {
		time.Sleep(1 * time.Second)
		client := b.torboxClientPool.GetClient(clientIndex)
		if info, err := client.GetTorrentInfo(int(torrentID)); err == nil {
			name = info.Name
			size = info.Size
		}
	}
	if name == "" {
		name = "Torrent"
	}

	client := b.torboxClientPool.GetClient(clientIndex)
	_, dlErr := client.RequestDownloadURL(int(torrentID), -1, "")
	if dlErr != nil {
		log.Printf("Torrent %d not ready yet, will monitor it: %s", int(torrentID), dlErr)

		b.sendMonitoringResponse(s, i, "Torrent", name, int(torrentID), sourceDescription, clientIndex)

		msg, msgErr := s.InteractionResponse(i.Interaction)
		if msgErr == nil {
			b.monitor.TrackTorrent(int(torrentID), clientIndex, i.Member.User.ID, i.Member.User.Username, i.Member.User.AvatarURL(""), i.ChannelID, msg.ID, name)
		}
		return
	}

	// Register a proxy link instead of using the direct TorBox URL
	internalUserID, _ := b.proxyServer.GetOrCreateUser("discord", i.Member.User.ID, i.Member.User.Username, i.Member.User.AvatarURL(""))

	sourceURL := magnetLink
	if len(torrentFile) > 0 {
		extracted, mErr := proxy.ExtractMagnetFromTorrentFile(torrentFile)
		if mErr == nil && extracted != "" {
			sourceURL = extracted
		} else if hashStr, okHash := data["hash"].(string); okHash && hashStr != "" {
			sourceURL = fmt.Sprintf("magnet:?xt=urn:btih:%s", hashStr)
		}
	}

	proxyLink, status := b.proxyServer.RegisterDownloadWithUser("torrent", int(torrentID), clientIndex, internalUserID, name, size, sourceURL)

	if status == 1 {
		err = fmt.Errorf("This torrent is already registered in your transfer history. Use /list-downloads or the link below.")
		b.sendAPIResponseAsEmbed(s, i, "Torrent Added", sourceDescription, resp, proxyLink, i.Member.User.ID, err, clientIndex)
		return
	} else if status == 2 {
		resp.Detail = fmt.Sprintf("%s (Cached across relay)", resp.Detail)
	}

	b.sendAPIResponseAsEmbed(s, i, "Torrent Added", sourceDescription, resp, proxyLink, i.Member.User.ID, nil, clientIndex)
}

func (b *Bot) handleAddWebDownload(s *discordgo.Session, i *discordgo.InteractionCreate) {
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})

	// Check if cache-only mode is enabled
	if b.proxyServer.GetSetting("cache_only", "false") == "true" {
		err := fmt.Errorf("Web downloads are disabled while CACHE_ONLY mode is active. Ask an administrator to disable cache-only mode in the dashboard.")
		b.sendAPIResponseAsEmbed(s, i, "Web Download Added", "", nil, "", i.Member.User.ID, err, -1)
		return
	}

	options := i.ApplicationCommandData().Options

	// Check GB limit
	if err := b.checkGBLimit(i.Member.User.ID); err != nil {
		b.sendError(s, i, "Storage Limit Reached", err)
		return
	}

	var downloadLink = options[0].StringValue()

	resp, clientIndex, err := b.torboxClientPool.AddWebDownloadWithFallback(downloadLink)

	if err != nil {
		if strings.Contains(err.Error(), "all API keys reached active limit") {
			totalKeys := b.torboxClientPool.GetClientCount()
			err = fmt.Errorf("All TorBox API keys (%d/%d) reached active download limit. Wait for an active transfer to complete.", totalKeys, totalKeys)
		}
		b.sendAPIResponseAsEmbed(s, i, "Web Download Added", downloadLink, nil, "", i.Member.User.ID, err, -1)
		return
	}

	if !resp.Success {
		if b.isUnsupportedHosterError(resp) {
			err = fmt.Errorf("Unsupported file hoster. Run /hosters or /search-hoster <name> to inspect supported providers.")
			b.sendAPIResponseAsEmbed(s, i, "Web Download Added", downloadLink, nil, "", i.Member.User.ID, err, clientIndex)
		} else if b.isDownloadTooLargeError(resp) {
			err = fmt.Errorf("File exceeds size limit: %s", resp.Detail)
			b.sendAPIResponseAsEmbed(s, i, "Web Download Added", downloadLink, nil, "", i.Member.User.ID, err, clientIndex)
		} else {
			b.sendAPIResponseAsEmbed(s, i, "Web Download Added", downloadLink, resp, "", i.Member.User.ID, nil, clientIndex)
		}
		return
	}

	data, ok := resp.Data.(map[string]interface{})
	if !ok {
		err = fmt.Errorf("failed to parse API response data")
		b.sendAPIResponseAsEmbed(s, i, "Add Web Download", downloadLink, nil, "", i.Member.User.ID, err, clientIndex)
		return
	}

	webdlID, ok := data["webdownload_id"].(float64)
	if !ok {
		err = fmt.Errorf("failed to parse webdownload_id from API response")
		b.sendAPIResponseAsEmbed(s, i, "Add Web Download", downloadLink, nil, "", i.Member.User.ID, err, clientIndex)
		return
	}

	name := "Getting info..."

	time.Sleep(1 * time.Second)
	client := b.torboxClientPool.GetClient(clientIndex)
	if info, err := client.GetWebDownloadInfo(int(webdlID)); err == nil {
		name = info.Name
	}

	if name == "" || name == "Getting info..." {
		name = "Web Download"
	}

	b.sendMonitoringResponse(s, i, "Web Download", name, int(webdlID), downloadLink, clientIndex)

	msg, msgErr := s.InteractionResponse(i.Interaction)
	if msgErr == nil {
		b.monitor.TrackWebDownload(int(webdlID), clientIndex, i.Member.User.ID, i.Member.User.Username, i.Member.User.AvatarURL(""), i.ChannelID, msg.ID, name)
	}
}

func (b *Bot) isDownloadNotCachedError(resp *torbox.APIResponse) bool {
	if resp == nil || resp.Success {
		return false
	}

	return resp.Error == "DOWNLOAD_NOT_CACHED"
}

func (b *Bot) checkGBLimit(discordID string) error {
	limitStr := b.proxyServer.GetSetting("user_gb_limit", "0")
	if limitStr == "0" || limitStr == "" {
		return nil
	}

	if b.proxyServer.IsAdmin(discordID) {
		return nil
	}

	limitGB, err := strconv.ParseInt(limitStr, 10, 64)
	if err != nil || limitGB <= 0 {
		return nil
	}

	limitBytes := limitGB * 1024 * 1024 * 1024
	lookupID := discordID
	if internalID, err := b.proxyServer.GetUserByProvider("discord", discordID); err == nil && internalID != "" {
		lookupID = internalID
	}
	totalBytes := b.proxyServer.GetUserTotalSize(lookupID)

	if totalBytes >= limitBytes {
		return fmt.Errorf("Monthly quota reached (%d GB limit · current usage: %s)", limitGB, formatBytes(totalBytes))
	}

	return nil
}

func (b *Bot) isDownloadTooLargeError(resp *torbox.APIResponse) bool {
	if resp == nil || resp.Success {
		return false
	}

	if resp.Error == "DOWNLOAD_TOO_LARGE" {
		return true
	}

	detailLower := strings.ToLower(resp.Detail)
	return strings.Contains(detailLower, "too large") ||
		strings.Contains(detailLower, "larger than")
}

func (b *Bot) isUnsupportedHosterError(resp *torbox.APIResponse) bool {
	if resp == nil || resp.Success {
		return false
	}

	detailLower := strings.ToLower(resp.Detail)
	return strings.Contains(detailLower, "not supported") ||
		strings.Contains(detailLower, "unsupported")
}

func (b *Bot) handleListDownloads(s *discordgo.Session, i *discordgo.InteractionCreate) {
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})

	allTorrents := []torbox.TorrentInfo{}
	allWebDLs := []torbox.WebDownloadInfo{}

	for idx := 0; idx < b.torboxClientPool.GetClientCount(); idx++ {
		client := b.torboxClientPool.GetClient(idx)

		torrents, err := client.ListTorrents()
		if err != nil {
			log.Printf("Error listing torrents from client #%d: %v", idx+1, err)
			continue
		}
		allTorrents = append(allTorrents, torrents...)

		webdls, err := client.ListWebDownloads()
		if err != nil {
			log.Printf("Error listing web downloads from client #%d: %v", idx+1, err)
			continue
		}
		allWebDLs = append(allWebDLs, webdls...)
	}

	var activeTorrents []torbox.TorrentInfo
	for _, t := range allTorrents {
		if t.Active && !t.DownloadFinished {
			activeTorrents = append(activeTorrents, t)
		}
	}

	var activeWebDLs []torbox.WebDownloadInfo
	for _, w := range allWebDLs {
		if w.Active && !w.DownloadFinished {
			activeWebDLs = append(activeWebDLs, w)
		}
	}

	embed := &discordgo.MessageEmbed{
		Title:       "relais · Active Transfers",
		Description: fmt.Sprintf("```text\nActive Torrents:  %d\nActive WebDLs:    %d\n```", len(activeTorrents), len(activeWebDLs)),
		Color:       embedColorNeutral,
		Fields:      []*discordgo.MessageEmbedField{},
		Footer: &discordgo.MessageEmbedFooter{
			Text: "relais · TorBox Relay",
		},
	}

	if len(activeTorrents) > 0 {
		var lines []string
		for _, t := range activeTorrents {
			progressBar := createProgressBar(t.Progress)
			speed := formatBytes(t.DownloadSpeed)
			lines = append(lines, fmt.Sprintf("#%-5d %s\n       %s %5.1f%% | S:%d P:%d | %s/s",
				t.ID, truncateString(t.Name, 36), progressBar, t.Progress, t.Seeds, t.Peers, speed))
		}
		torrentList := strings.Join(lines, "\n")
		if len(torrentList) > 980 {
			torrentList = torrentList[:980] + "..."
		}
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:   "TORRENTS",
			Value:  fmt.Sprintf("```text\n%s\n```", torrentList),
			Inline: false,
		})
	}

	if len(activeWebDLs) > 0 {
		var lines []string
		for _, w := range activeWebDLs {
			progressBar := createProgressBar(w.Progress)
			speed := formatBytes(w.DownloadSpeed)
			lines = append(lines, fmt.Sprintf("#%-5d %s\n       %s %5.1f%% | %s/s",
				w.ID, truncateString(w.Name, 36), progressBar, w.Progress, speed))
		}
		webdlList := strings.Join(lines, "\n")
		if len(webdlList) > 980 {
			webdlList = webdlList[:980] + "..."
		}
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:   "WEB DOWNLOADS",
			Value:  fmt.Sprintf("```text\n%s\n```", webdlList),
			Inline: false,
		})
	}

	if len(activeTorrents) == 0 && len(activeWebDLs) == 0 {
		embed.Description = "```text\nStatus:  [○ IDLE · NO ACTIVE TRANSFERS]\n```"
	}

	s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Embeds: &[]*discordgo.MessageEmbed{embed},
	})
}

func (b *Bot) handleTorrentStatus(s *discordgo.Session, i *discordgo.InteractionCreate) {
	b.handleDownloadStatus(s, i, "torrent")
}

func (b *Bot) handleWebDLStatus(s *discordgo.Session, i *discordgo.InteractionCreate) {
	b.handleDownloadStatus(s, i, "webdl")
}

func (b *Bot) handleDownloadStatus(s *discordgo.Session, i *discordgo.InteractionCreate, dlType string) {
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})

	options := i.ApplicationCommandData().Options
	dlID := int(options[0].IntValue())

	callerDiscordID := i.Member.User.ID
	isAdmin := b.proxyServer.IsAdmin(callerDiscordID)
	callerInternalID, _ := b.proxyServer.GetUserByProvider("discord", callerDiscordID)
	if !isAdmin {
		if _, sameUser, exists := b.proxyServer.FindExistingDownload(dlType, dlID, callerInternalID); exists && !sameUser {
			b.sendError(s, i, "Access Denied", fmt.Errorf("you do not have permission to view this download"))
			return
		}
	}

	var foundClientIndex int
	var err error
	var name, state string
	var progress, ratio float64
	var downloaded, size, dlSpeed, upSpeed int64
	var seeds, peers int
	var active, finished, present bool

	if dlType == "torrent" {
		var info *torbox.TorrentInfo
		for idx := 0; idx < b.torboxClientPool.GetClientCount(); idx++ {
			if info, err = b.torboxClientPool.GetClient(idx).GetTorrentInfo(dlID); err == nil {
				foundClientIndex = idx
				name = info.Name
				progress = info.Progress
				dlSpeed = info.DownloadSpeed
				upSpeed = info.UploadSpeed
				seeds = info.Seeds
				peers = info.Peers
				state = info.DownloadState
				downloaded = info.Downloaded
				size = info.Size
				ratio = info.Ratio
				present = info.DownloadPresent
				finished = info.DownloadFinished
				active = info.Active
				break
			}
		}
	} else {
		var info *torbox.WebDownloadInfo
		for idx := 0; idx < b.torboxClientPool.GetClientCount(); idx++ {
			if info, err = b.torboxClientPool.GetClient(idx).GetWebDownloadInfo(dlID); err == nil {
				foundClientIndex = idx
				name = info.Name
				progress = info.Progress
				dlSpeed = info.DownloadSpeed
				state = info.DownloadState
				downloaded = info.Downloaded
				size = info.Size
				present = info.DownloadPresent
				finished = info.DownloadFinished
				active = info.Active
				break
			}
		}
	}

	if err != nil {
		b.sendError(s, i, "Error getting "+dlType+" info", err)
		return
	}

	progressBar := createProgressBar(progress)

	statusBadge := "[○ PAUSED]"
	embedColor := embedColorNeutral
	if active {
		statusBadge = "[● DOWNLOADING]"
	}
	if finished {
		statusBadge = "[● READY · DOWNLOAD AVAILABLE]"
		embedColor = embedColorEmerald
	}

	titleType := "Torrent"
	if dlType != "torrent" {
		titleType = "Web Download"
	}

	var rows []string
	rows = append(rows, fmt.Sprintf("Status:    %s (%s)", statusBadge, state))
	rows = append(rows, fmt.Sprintf("Progress:  %s %.1f%%", progressBar, progress))
	rows = append(rows, fmt.Sprintf("Volume:    %s / %s", formatBytes(downloaded), formatBytes(size)))
	if dlType == "torrent" {
		rows = append(rows, fmt.Sprintf("Speed:     ↓ %s/s · ↑ %s/s", formatBytes(dlSpeed), formatBytes(upSpeed)))
		rows = append(rows, fmt.Sprintf("Swarm:     %d seeds · %d peers · ratio %.2f", seeds, peers, ratio))
	} else {
		rows = append(rows, fmt.Sprintf("Speed:     ↓ %s/s", formatBytes(dlSpeed)))
	}

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("relais · %s #%d", titleType, dlID),
		Description: fmt.Sprintf("**%s**\n```text\n%s\n```", name, strings.Join(rows, "\n")),
		Color:       embedColor,
		Footer: &discordgo.MessageEmbedFooter{
			Text: "relais · TorBox Relay",
		},
	}

	if finished && present {
		internalUserID, _ := b.proxyServer.GetOrCreateUser("discord", i.Member.User.ID, i.Member.User.Username, i.Member.User.AvatarURL(""))
		proxyLink, _ := b.proxyServer.RegisterDownloadWithUser(dlType, dlID, foundClientIndex, internalUserID, name, size)

		btnLabel := "Download Link"
		if dlType == "torrent" {
			btnLabel = "Download ZIP"
		}

		browseLink := strings.Replace(proxyLink, "/dl/", "/browse/", 1)
		buttons := []discordgo.MessageComponent{
			discordgo.Button{
				Label: btnLabel,
				Style: discordgo.LinkButton,
				URL:   proxyLink,
			},
			discordgo.Button{
				Label: "Browse Files",
				Style: discordgo.LinkButton,
				URL:   browseLink,
			},
		}

		s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
			Embeds: &[]*discordgo.MessageEmbed{embed},
			Components: &[]discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: buttons,
				},
			},
		})
		return
	}

	s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Embeds: &[]*discordgo.MessageEmbed{embed},
	})
}

func (b *Bot) sendAPIResponseAsEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, title, link string, resp *torbox.APIResponse, downloadLink, userID string, err error, clientIndex int) {
	var embed *discordgo.MessageEmbed
	var components []discordgo.MessageComponent
	var content string

	if clientIndex >= 0 {
		log.Printf("Response sent using API Key #%d", clientIndex+1)
	}

	if err != nil {
		block := fmt.Sprintf("Status:   [▲ ERROR]\nDetail:   %s", truncateString(err.Error(), 240))
		if link != "" {
			block += fmt.Sprintf("\nSource:   %s", truncateString(link, 72))
		}
		embed = &discordgo.MessageEmbed{
			Title:       fmt.Sprintf("relais · %s Failed", title),
			Description: fmt.Sprintf("```text\n%s\n```", block),
			Color:       embedColorAmber,
			Footer:      &discordgo.MessageEmbedFooter{Text: "relais · TorBox Relay"},
		}
	} else if !resp.Success {
		block := fmt.Sprintf("Status:   [▲ REJECTED]\nDetail:   %s\nSource:   %s", truncateString(resp.Detail, 200), truncateString(link, 72))
		embed = &discordgo.MessageEmbed{
			Title:       fmt.Sprintf("relais · %s Warning", title),
			Description: fmt.Sprintf("```text\n%s\n```", block),
			Color:       embedColorAmber,
			Footer:      &discordgo.MessageEmbedFooter{Text: "relais · TorBox Relay"},
		}
	} else {
		if downloadLink != "" {
			content = fmt.Sprintf("<@%s>", userID)
			block := fmt.Sprintf(
				"Status:   [● CACHED · DOWNLOAD READY]\nDetail:   %s\nStorage:  TorBox Relay Proxy (Permanent Link)\nSource:   %s",
				truncateString(resp.Detail, 120),
				truncateString(link, 72),
			)
			embed = &discordgo.MessageEmbed{
				Title:       fmt.Sprintf("relais · %s", title),
				Description: fmt.Sprintf("```text\n%s\n```", block),
				Color:       embedColorEmerald,
				Timestamp:   time.Now().Format(time.RFC3339),
				Footer:      &discordgo.MessageEmbedFooter{Text: "relais · TorBox Relay"},
			}

			browseLink := strings.Replace(downloadLink, "/dl/", "/browse/", 1)
			buttons := []discordgo.MessageComponent{
				discordgo.Button{
					Label: "Download Link",
					Style: discordgo.LinkButton,
					URL:   downloadLink,
				},
				discordgo.Button{
					Label: "Browse Files",
					Style: discordgo.LinkButton,
					URL:   browseLink,
				},
			}

			components = []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: buttons,
				},
			}
		} else {
			block := fmt.Sprintf(
				"Status:   [● ACCEPTED]\nDetail:   %s\nSource:   %s",
				truncateString(resp.Detail, 140),
				truncateString(link, 72),
			)
			embed = &discordgo.MessageEmbed{
				Title:       fmt.Sprintf("relais · %s", title),
				Description: fmt.Sprintf("```text\n%s\n```", block),
				Color:       embedColorEmerald,
				Footer:      &discordgo.MessageEmbedFooter{Text: "relais · TorBox Relay"},
			}
		}
	}

	var contentPtr *string
	if content != "" {
		contentPtr = &content
	}

	s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Content:    contentPtr,
		Embeds:     &[]*discordgo.MessageEmbed{embed},
		Components: &components,
	})
}

func (b *Bot) sendMonitoringResponse(s *discordgo.Session, i *discordgo.InteractionCreate, downloadType, name string, id int, link string, clientIndex int) {
	if clientIndex >= 0 {
		log.Printf("Monitoring %s %d using API Key #%d", downloadType, id, clientIndex+1)
	}

	block := fmt.Sprintf(
		"Status:   [● QUEUED · MONITORING]\nTarget:   %s\nID:       #%d (%s)\nSource:   %s",
		truncateString(name, 64),
		id,
		downloadType,
		truncateString(link, 72),
	)

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("relais · %s Added", downloadType),
		Description: fmt.Sprintf("```text\n%s\n```", block),
		Color:       embedColorNeutral,
		Timestamp:   time.Now().Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: "You will be notified upon completion · /list-downloads for live progress",
		},
	}

	content := fmt.Sprintf("<@%s>", i.Member.User.ID)
	s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Content: &content,
		Embeds:  &[]*discordgo.MessageEmbed{embed},
	})
}

func (b *Bot) sendError(s *discordgo.Session, i *discordgo.InteractionCreate, title string, err error) {
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("relais · %s", title),
		Description: fmt.Sprintf("```text\nStatus:   [▲ ERROR]\nDetail:   %s\n```", truncateString(err.Error(), 240)),
		Color:       embedColorAmber,
		Footer:      &discordgo.MessageEmbedFooter{Text: "relais · TorBox Relay"},
	}

	s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Embeds: &[]*discordgo.MessageEmbed{embed},
	})
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

func hasMediaFiles(files []torbox.TorrentFile) bool {
	for _, f := range files {
		if isMediaName(f.Name) {
			return true
		}
	}
	return false
}

func isMediaName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".mp4") ||
		strings.HasSuffix(lower, ".mkv") ||
		strings.HasSuffix(lower, ".webm") ||
		strings.HasSuffix(lower, ".png") ||
		strings.HasSuffix(lower, ".jpg") ||
		strings.HasSuffix(lower, ".jpeg") ||
		strings.HasSuffix(lower, ".gif") ||
		strings.HasSuffix(lower, ".webp")
}

func (b *Bot) handleDashboard(s *discordgo.Session, i *discordgo.InteractionCreate) {
	dashboardURL := b.proxyServer.GetBaseURL() + "/dashboard"
	embed := &discordgo.MessageEmbed{
		Title:       "relais · Web Dashboard",
		Description: fmt.Sprintf("```text\nEndpoint:  %s\nAuth:      Discord OAuth2\nFeatures:  Transfers · Telemetry · Cloud Push · API Tokens\n```", dashboardURL),
		Color:       embedColorNeutral,
		Footer:      &discordgo.MessageEmbedFooter{Text: "relais · Self-Hosted TorBox Relay"},
	}

	buttons := []discordgo.MessageComponent{
		discordgo.Button{
			Label: "Open Dashboard",
			Style: discordgo.LinkButton,
			URL:   dashboardURL,
		},
	}

	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: buttons,
				},
			},
			Flags: discordgo.MessageFlagsEphemeral, // Only the user can see this message
		},
	})
}
