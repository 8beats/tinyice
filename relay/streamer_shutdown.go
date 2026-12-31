package relay

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// shutdownCommandWaitDelay bounds how long Wait waits for the command's
// output pipes after the context kills `sh`. A grandchild that keeps
// stdout open would otherwise hold CombinedOutput past the deadline.
const shutdownCommandWaitDelay = 200 * time.Millisecond

// RunShutdownCommand runs command (an AutoDJ's on_shutdown_command) through
// `sh -c` when the streamer is playing, and waits for it until ctx ends.
// It returns false when nothing ran because the streamer isn't playing.
//
// The command gets the on_play_command variables for the track playing now
// (TINYICE_ARTIST, TINYICE_TITLE, TINYICE_ALBUM, TINYICE_FILE,
// TINYICE_MOUNT), plus TINYICE_POSITION (seconds played, paused time not
// counted) and TINYICE_DURATION (seconds, 0 when unknown).
//
// It deliberately does not use the streamer's own context: the server is
// stopping, and the caller's deadline is the only limit that matters.
func (s *Streamer) RunShutdownCommand(ctx context.Context, command string) (bool, error) {
	s.mu.RLock()
	playing := s.State == StatePlaying && s.CurrentFilePath != ""
	artist, title, album := s.CurrentArtist, s.CurrentTitle, s.CurrentAlbum
	filePath, mount, dir := s.CurrentFilePath, s.OutputMount, s.MusicDir
	started, duration := s.CurrentFileTime, s.CurrentFileDuration
	s.mu.RUnlock()
	if !playing || command == "" {
		return false, nil
	}

	position := 0.0
	if !started.IsZero() {
		position = (time.Since(started) - time.Duration(s.CurrentPausedNanos.Load())).Seconds()
		if position < 0 {
			position = 0
		}
		if d := duration.Seconds(); d > 0 && position > d {
			position = d
		}
	}

	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = dir
	cmd.WaitDelay = shutdownCommandWaitDelay
	cmd.Env = append(os.Environ(),
		"TINYICE_ARTIST="+artist,
		"TINYICE_TITLE="+title,
		"TINYICE_ALBUM="+album,
		"TINYICE_FILE="+filePath,
		"TINYICE_MOUNT="+mount,
		"TINYICE_POSITION="+strconv.FormatFloat(position, 'f', 3, 64),
		"TINYICE_DURATION="+strconv.FormatFloat(duration.Seconds(), 'f', 3, 64),
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return true, fmt.Errorf("%w (output: %q)", err, strings.TrimSpace(string(output)))
	}
	return true, nil
}
