package relay

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func playingStreamer(t *testing.T) *Streamer {
	t.Helper()
	s := &Streamer{
		OutputMount:     "/auto",
		MusicDir:        t.TempDir(),
		State:           StatePlaying,
		CurrentArtist:   "Artist",
		CurrentTitle:    "Title",
		CurrentAlbum:    "Album",
		CurrentFilePath: "/radio/queue/mix.mp3",
		CurrentFileTime: time.Now().Add(-5 * time.Second),
	}
	s.CurrentPausedNanos.Store(int64(time.Second))
	return s
}

// The shutdown command gets the on-play variables plus the position.
func TestRunShutdownCommandPassesTrackAndPosition(t *testing.T) {
	s := playingStreamer(t)
	out := filepath.Join(t.TempDir(), "env")

	ran, err := s.RunShutdownCommand(context.Background(), "env > "+out)
	if err != nil || !ran {
		t.Fatalf("RunShutdownCommand = %v, %v; want true, nil", ran, err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			env[k] = v
		}
	}
	for k, want := range map[string]string{
		"TINYICE_ARTIST": "Artist", "TINYICE_TITLE": "Title", "TINYICE_ALBUM": "Album",
		"TINYICE_FILE": "/radio/queue/mix.mp3", "TINYICE_MOUNT": "/auto", "TINYICE_DURATION": "0.000",
	} {
		if env[k] != want {
			t.Errorf("%s = %q, want %q", k, env[k], want)
		}
	}
	// 5 s since the start, 1 s of it paused.
	pos, err := strconv.ParseFloat(env["TINYICE_POSITION"], 64)
	if err != nil || pos < 3.9 || pos > 5 {
		t.Errorf("TINYICE_POSITION = %q, want about 4", env["TINYICE_POSITION"])
	}
}

func TestRunShutdownCommandSkipsAStoppedStreamer(t *testing.T) {
	for _, state := range []StreamerState{StateStopped, StatePaused} {
		s := playingStreamer(t)
		s.State = state
		out := filepath.Join(t.TempDir(), "ran")
		ran, err := s.RunShutdownCommand(context.Background(), "touch "+out)
		if ran || err != nil {
			t.Errorf("state %d: RunShutdownCommand = %v, %v; want false, nil", state, ran, err)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("state %d: the command ran", state)
		}
	}
}

// A command that hangs, even one whose child keeps its output open, is
// killed at the deadline: shutdown must never wait for it.
func TestRunShutdownCommandStopsAtTheDeadline(t *testing.T) {
	s := playingStreamer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	ran, err := s.RunShutdownCommand(ctx, "sleep 30 & sleep 30")
	if !ran || err == nil {
		t.Fatalf("RunShutdownCommand = %v, %v; want true and an error", ran, err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("returned after %v, want about 200ms", d)
	}
}

// A rescan adds new files and drops the entries of deleted ones, and keeps
// the cursor on the same next track.
func TestRescanMusicDirAddsAndRemoves(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b, c := write("a.mp3"), write("b.mp3"), write("c.mp3")
	outside := filepath.Join(t.TempDir(), "gone.mp3") // not in music_dir: left alone

	s := &Streamer{MusicDir: dir, NextID: 1, titleCache: map[string]string{},
		idleCh: make(chan string, 10)}
	if _, _, err := s.RescanMusicDir(); err != nil {
		t.Fatal(err)
	}
	s.Playlist = append(s.Playlist, PlaylistSong{Path: outside, ID: s.NextID})
	s.NextID++
	s.CurrentPos = 2 // next up: c.mp3

	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	d := write("d.mp3")
	version := s.PlaylistVersion

	added, removed, err := s.RescanMusicDir()
	if err != nil {
		t.Fatal(err)
	}
	if added != 1 || removed != 1 {
		t.Errorf("added, removed = %d, %d; want 1, 1", added, removed)
	}
	var got []string
	for _, ps := range s.Playlist {
		got = append(got, ps.Path)
	}
	want := []string{b, c, outside, d}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("playlist = %v, want %v", got, want)
	}
	if s.Playlist[s.CurrentPos].Path != c {
		t.Errorf("cursor on %s, want %s", s.Playlist[s.CurrentPos].Path, c)
	}
	if s.PlaylistVersion == version {
		t.Error("PlaylistVersion didn't change")
	}

	// Nothing changed: nothing added or removed.
	if added, removed, _ := s.RescanMusicDir(); added != 0 || removed != 0 {
		t.Errorf("second scan: added, removed = %d, %d; want 0, 0", added, removed)
	}
}
