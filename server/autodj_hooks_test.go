package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DatanoiseTV/tinyice/config"
)

// Zamboni's limited token can rescan /auto's music_dir, and only /auto's.
func TestLimitedTokenCanRescanItsMount(t *testing.T) {
	s, h := scopedTokenServer(t)
	addToken(s, "ti_limited", "zamboni", []string{"/auto"}, zamboniLimits, "")
	addToken(s, "ti_readonly", "zamboni", []string{"/auto"}, []string{"read"}, "")

	dir := s.StreamerM.GetStreamer("/auto").GetMusicDir()
	if err := os.WriteFile(filepath.Join(dir, "new.mp3"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	w := bearer(h, "ti_limited", http.MethodPost, "/api/autodj/%2Fauto/scan", "")
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/autodj/%%2Fauto/scan: %d %s", w.Code, w.Body)
	}
	var got struct{ Added, Removed, PlaylistLen int }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Added != 1 || got.Removed != 0 {
		t.Errorf("answer %s, want added 1, removed 0", w.Body)
	}
	if w := bearer(h, "ti_limited", http.MethodPost, "/api/autodj/scan?mount=/auto", ""); w.Code != http.StatusOK {
		t.Errorf("POST /api/autodj/scan?mount=/auto: %d %s", w.Code, w.Body)
	}

	for _, c := range []struct{ token, method, target string }{
		{"ti_limited", http.MethodPost, "/api/autodj/scan?mount=/other"},
		{"ti_limited", http.MethodPost, "/api/autodj/%2Fother/scan"},
		{"ti_limited", http.MethodGet, "/api/autodj/%2Fauto/scan"},
		{"ti_readonly", http.MethodPost, "/api/autodj/%2Fauto/scan"},
	} {
		if w := bearer(h, c.token, c.method, c.target, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s %s %s: %d, want 403", c.token, c.method, c.target, w.Code)
		}
	}
}

// The shutdown commands run for the playing AutoDJs only, and never hold
// the shutdown past their timeout.
func TestRunShutdownCommands(t *testing.T) {
	s, _ := scopedTokenServer(t)
	out := filepath.Join(t.TempDir(), "mounts")
	s.Config.AutoDJs[0].OnShutdownCommand = `echo "$TINYICE_MOUNT $TINYICE_FILE" >> ` + out + `; sleep 30`
	s.Config.AutoDJs[1].OnShutdownCommand = `echo "$TINYICE_MOUNT" >> ` + out

	st := s.StreamerM.GetStreamer("/auto")
	st.CurrentFilePath = "/radio/queue/mix.mp3" // written before Play takes the lock
	st.Play()
	// /other stays stopped: its command must not run.

	start := time.Now()
	s.RunShutdownCommands(300 * time.Millisecond)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("RunShutdownCommands took %v, want about 300ms", d)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != "/auto /radio/queue/mix.mp3" {
		t.Errorf("commands wrote %q, want only /auto's line", got)
	}
}

// on_shutdown_command is set and read through the API like on_play_command.
func TestAutoDJShutdownCommandThroughTheAPI(t *testing.T) {
	dir := t.TempDir()
	dj := &config.AutoDJConfig{Name: "dj", Mount: "/a", MusicDir: dir, Format: "mp3", Bitrate: 128}
	s := newAutoDJTestServer(t, dj)
	t.Cleanup(func() { s.StreamerM.DeleteStreamer("/a") })

	w := httptest.NewRecorder()
	body := `{"music_dir":` + quote(dir) + `,"on_shutdown_command":"zamboni on-event shutdown"}`
	s.apiUpdateAutoDJ(w, autoDJRequest(http.MethodPut, "/api/autodj?mount=/a", body))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", w.Code, w.Body)
	}
	if dj.OnShutdownCommand != "zamboni on-event shutdown" {
		t.Errorf("config on_shutdown_command = %q", dj.OnShutdownCommand)
	}

	w = httptest.NewRecorder()
	s.apiGetAutoDJ(w, autoDJRequest(http.MethodGet, "/api/autodj", ""))
	var list []struct {
		OnShutdownCommand string `json:"on_shutdown_command"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("GET: %v %s", err, w.Body)
	}
	if list[0].OnShutdownCommand != "zamboni on-event shutdown" {
		t.Errorf("GET on_shutdown_command = %q", list[0].OnShutdownCommand)
	}
}
