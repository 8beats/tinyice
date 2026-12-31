package server

// AutoDJ shutdown command and rescan endpoint (8beats fork, 8beats/tinyice#7).

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/DatanoiseTV/tinyice/logger"
)

// ShutdownCommandsTimeout bounds RunShutdownCommands as a whole: the
// commands run in parallel and are killed when it runs out.
const ShutdownCommandsTimeout = 3 * time.Second

// RunShutdownCommands runs the on_shutdown_command of every AutoDJ that is
// playing, in parallel, and returns once they all finished or timeout ran
// out, whichever comes first. Call it before Shutdown: Shutdown stops the
// AutoDJs, and can itself time out on open streams.
func (s *Server) RunShutdownCommands(timeout time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var wg sync.WaitGroup
	for _, adj := range s.Config.AutoDJs {
		if adj.OnShutdownCommand == "" {
			continue
		}
		st := s.StreamerM.GetStreamer(adj.Mount)
		if st == nil {
			continue
		}
		mount, command := adj.Mount, adj.OnShutdownCommand
		wg.Add(1)
		go func() {
			defer wg.Done()
			ran, err := st.RunShutdownCommand(ctx, command)
			switch {
			case err != nil:
				logger.L.Warnw("on_shutdown_command failed", "mount", mount, "error", err)
			case ran:
				logger.L.Infow("on_shutdown_command completed", "mount", mount)
			}
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	// The commands are killed when ctx ends; the extra second only lets
	// Wait return. Never wait longer than that, whatever a command does.
	select {
	case <-done:
	case <-time.After(timeout + time.Second):
		logger.L.Warnw("on_shutdown_command still running, shutting down anyway")
	}
}

// apiAutoDJScan rescans an AutoDJ's music_dir: new files are added to the
// playlist, deleted ones removed. Zamboni calls it after it changes the
// safety playlist's folder.
func (s *Server) apiAutoDJScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.isCSRFSafe(r) {
		jsonError(w, "Forbidden", http.StatusForbidden)
		return
	}
	mount, ok := s.requireMountAccess(w, r, "")
	if !ok {
		return
	}
	streamer := s.StreamerM.GetStreamer(mount)
	if streamer == nil {
		jsonError(w, "Streamer not found", http.StatusNotFound)
		return
	}
	added, removed, err := streamer.RescanMusicDir()
	if err != nil {
		logger.L.Warnw("AutoDJ rescan failed", "mount", mount, "error", err)
		jsonError(w, "Scan failed: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	jsonResponse(w, map[string]any{
		"status":       "scanned",
		"added":        added,
		"removed":      removed,
		"playlist_len": streamer.GetStats().PlaylistLen,
	})
}
