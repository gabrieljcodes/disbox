package proxy

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestStore_SQLiteEndToEnd(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	defer db.Close()

	st := NewStore(db, "0123456789abcdef0123456789abcdef")
	if !st.IsSQLite() {
		t.Fatal("expected Store.IsSQLite() to be true")
	}

	if err := st.CreateTables(); err != nil {
		t.Fatalf("CreateTables failed: %v", err)
	}

	// Users & sessions
	userID, err := st.GetOrCreateUser("discord", "999000111", "operator", "https://example.com/a.png")
	if err != nil || userID == "" {
		t.Fatalf("GetOrCreateUser failed: id=%q err=%v", userID, err)
	}
	userID2, err := st.GetOrCreateUser("discord", "999000111", "operator_updated", "https://example.com/b.png")
	if err != nil || userID2 != userID {
		t.Fatalf("expected same user id on upsert: got %q want %q (err=%v)", userID2, userID, err)
	}

	if err := st.SaveSession("sess_abc", userID); err != nil {
		t.Fatalf("SaveSession failed: %v", err)
	}
	gotID, gotName, _, ok := st.GetSessionUser("sess_abc")
	if !ok || gotID != userID || gotName != "operator_updated" {
		t.Fatalf("GetSessionUser mismatch: ok=%v id=%q name=%q", ok, gotID, gotName)
	}

	// API tokens
	tok := generateAPIToken()
	if err := st.CreateAPIToken(tok, userID, "CLI Key"); err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}
	tokens, err := st.ListAPITokens(userID)
	if err != nil || len(tokens) != 1 || tokens[0].Name != "CLI Key" {
		t.Fatalf("ListAPITokens failed: %+v err=%v", tokens, err)
	}

	// Download links & history
	if err := st.SaveDownloadLink("tok_dl_1", "torrent", 42, 0); err != nil {
		t.Fatalf("SaveDownloadLink failed: %v", err)
	}
	if err := st.SaveHistory(userID, "tok_dl_1", "tok_dl_1", "Archive.mkv", "torrent", 42, 0, 1024*1024, "magnet:?xt=urn:btih:abc"); err != nil {
		t.Fatalf("SaveHistory failed: %v", err)
	}
	hist, err := st.GetUserHistory(userID)
	if err != nil || len(hist) != 1 || hist[0].Name != "Archive.mkv" {
		t.Fatalf("GetUserHistory failed: %+v err=%v", hist, err)
	}

	displayName, err := st.SetCustomDownloadName(userID, "tok_dl_1", "Renamed.mkv")
	if err != nil || displayName != "Renamed.mkv" {
		t.Fatalf("SetCustomDownloadName failed: %q err=%v", displayName, err)
	}

	// Settings, Access Control, Announcements, FTP & Cloud
	st.InitDefaultSettings([]string{"tb_test_key"})
	if got := st.GetSetting("cache_only", "true"); got != "false" {
		t.Fatalf("expected cache_only=false, got %q", got)
	}
	st.ToggleAccessList("whitelist", true)
	wl, _ := st.GetAccessSettings()
	if wl != "true" {
		t.Fatalf("expected whitelist_enabled=true, got %q", wl)
	}
	if err := st.AddToAccessList(userID, "whitelist", "admin"); err != nil {
		t.Fatalf("AddToAccessList failed: %v", err)
	}
	st.AddGlobalAnnouncement("Relay maintenance window")
	anns := st.GetGlobalAnnouncements()
	if len(anns) != 1 || anns[0].Message != "Relay maintenance window" {
		t.Fatalf("GetGlobalAnnouncements failed: %+v", anns)
	}
	if err := st.SaveFTPConfig(userID, "ftp.local", "user", "secret"); err != nil {
		t.Fatalf("SaveFTPConfig failed: %v", err)
	}
	h, u, p, err := st.GetFTPConfig(userID)
	if err != nil || h != "ftp.local" || u != "user" || p != "secret" {
		t.Fatalf("GetFTPConfig mismatch: %q %q %q err=%v", h, u, p, err)
	}
	if err := st.SaveCloudConfig(userID, CloudConfig{Google: "g_tok", Dropbox: "d_tok"}); err != nil {
		t.Fatalf("SaveCloudConfig failed: %v", err)
	}
	cc, err := st.GetCloudConfig(userID)
	if err != nil || cc.Google != "g_tok" || cc.Dropbox != "d_tok" {
		t.Fatalf("GetCloudConfig mismatch: %+v err=%v", cc, err)
	}
	if _, err := st.GetNonDeletedHistory(0); err != nil {
		t.Fatalf("GetNonDeletedHistory failed: %v", err)
	}
}
