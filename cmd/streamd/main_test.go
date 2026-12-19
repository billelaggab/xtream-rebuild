package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFFmpegArgs(t *testing.T) {
	args, dir, err := ffmpegArgs(5, "http://example.com/live.m3u8", "/hls")
	if err != nil {
		t.Fatal(err)
	}
	if dir != "/hls/live/5" && dir != `\hls\live\5` {
		t.Logf("dir=%q", dir)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-i http://example.com/live.m3u8", "-c copy", "-f hls", "-hls_flags delete_segments+independent_segments+omit_endlist", "index.m3u8"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "-re ") || strings.HasPrefix(joined, "-re") {
		t.Error("live sources must not use -re")
	}
}

func TestFFmpegArgsRepeatsLocalFile(t *testing.T) {
	args, _, err := ffmpegArgs(9, "sample.mp4", "/hls")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-re -i sample.mp4") {
		t.Errorf("local file source should be read at native rate: %q", joined)
	}
}

func TestIsLiveSource(t *testing.T) {
	if !isLiveSource("HTTP://example.com/a") {
		t.Error("http should be live source")
	}
	if !isLiveSource("rtmp://example.com/live/a") {
		t.Error("rtmp should be live source")
	}
	if isLiveSource("C:\\video.mp4") || isLiveSource("/videos/a.mp4") {
		t.Error("local paths are not live sources")
	}
}

func TestTailBufferKeepsEnd(t *testing.T) {
	b := newTailBuffer(8)
	_, _ = b.Write([]byte("abcdef"))
	_, _ = b.Write([]byte("ghijkl"))
	if got := b.String(); got != "efghijkl" {
		t.Fatalf("got %q", got)
	}
}

func TestFFmpegArgsWithTranscodeProfile(t *testing.T) {
	d := desiredStream{
		ID:        12,
		Name:      "News",
		SourceURL: "http://example.com/live.ts",
		TranscodeProfile: &desiredTranscodeProfile{
			ID: 3, Name: "720p", VideoCodec: "libx264", AudioCodec: "aac",
			VideoBitrateKbps: 2500, AudioBitrateKbps: 128,
			Width: 1280, Height: 720, Preset: "veryfast",
		},
	}
	args, dirs, err := ffmpegArgsForStream(d, "/hls")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-c:v libx264", "-preset veryfast", "-b:v 2500k", "-maxrate 2500k",
		"-vf scale=1280:720", "-c:a aac", "-b:a 128k", "-f hls", "index.m3u8",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("transcode args %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "-c copy") {
		t.Errorf("transcoded stream must not use -c copy: %q", joined)
	}
	if len(dirs) != 1 {
		t.Fatalf("expected only the live dir, got %v", dirs)
	}
}

func TestFFmpegArgsWithTVArchive(t *testing.T) {
	d := desiredStream{
		ID:                7,
		Name:              "Archive",
		SourceURL:         "http://example.com/stream",
		TVArchive:         true,
		TVArchiveDuration: 3,
	}
	args, dirs, err := ffmpegArgsForStream(d, "/hls")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if strings.Count(joined, "-f hls") != 2 {
		t.Fatalf("expected live and archive HLS outputs, got %q", joined)
	}
	if !strings.Contains(joined, "timeshift") {
		t.Errorf("archive output should live under the timeshift dir: %q", joined)
	}
	// 3 days at 4 second segments.
	if !strings.Contains(joined, "-hls_list_size 64800") {
		t.Errorf("unexpected archive hls_list_size: %q", joined)
	}
	if len(dirs) != 2 {
		t.Fatalf("expected live and archive dirs, got %v", dirs)
	}
}

func TestOnDemandDemandMarker(t *testing.T) {
	hlsDir := t.TempDir()
	a := &agent{
		cfg: config{
			HLSDir:       hlsDir,
			OnDemandIdle: 30 * time.Second,
		},
		procs:   map[int64]*processInfo{},
		desired: map[int64]desiredStream{},
	}
	d := desiredStream{ID: 42, OnDemand: true}
	now := time.Now()
	if a.isDemanded(d, now) {
		t.Fatal("on-demand stream without marker must not be demanded")
	}
	marker := a.demandPath(42)
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !a.isDemanded(d, now) {
		t.Fatal("fresh demand marker should mark the stream as demanded")
	}
	old := now.Add(-45 * time.Second)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	if a.isDemanded(d, now) {
		t.Fatal("expired demand marker must not demand the stream")
	}
	alwaysOn := desiredStream{ID: 43}
	if !a.isDemanded(alwaysOn, now) {
		t.Fatal("always-on streams are always demanded")
	}
}

func TestHeartbeatPayloadIncludesTelemetry(t *testing.T) {
	a := &agent{
		cfg: config{Version: "0.3.0", HLSDir: t.TempDir(), MaxStreams: 50},
		procs: map[int64]*processInfo{
			5: {
				streamID: 5, name: "News", status: "running", pid: 1234, restarts: 2,
				startedAt: time.Now().UTC(),
				desired:   desiredStream{ID: 5, Name: "News", SourceURL: "http://example.com/live.ts"},
			},
		},
		telemetry: &telemetryCollector{},
	}
	hb := a.heartbeatPayload(9)
	if hb.ServerID != 9 || hb.Version != "0.3.0" || hb.AgentVersion != "0.3.0" {
		t.Fatalf("unexpected heartbeat header: %+v", hb)
	}
	if hb.MaxStreams != 50 {
		t.Fatalf("expected max_streams 50, got %d", hb.MaxStreams)
	}
	if hb.ActiveStreams != 1 || hb.ActiveClients != 1 {
		t.Fatalf("expected active counts 1, got %d/%d", hb.ActiveStreams, hb.ActiveClients)
	}
	if len(hb.Processes) != 1 {
		t.Fatalf("expected one process, got %d", len(hb.Processes))
	}
	p := hb.Processes[0]
	if p.StreamID != 5 || p.RestartCount != 2 || p.PID != 1234 || p.Source != "http://example.com/live.ts" {
		t.Fatalf("unexpected process payload: %+v", p)
	}
	if p.StartedAt == nil {
		t.Fatal("expected started_at")
	}
}

func TestDesiredPathUsesServerID(t *testing.T) {
	if got := newAPIClient("http://api", "tok", 0).desiredPath(); got != "/internal/streamd/desired" {
		t.Fatalf("desiredPath default = %q", got)
	}
	if got := newAPIClient("http://api", "tok", 7).desiredPath(); got != "/internal/streamd/desired?server_id=7" {
		t.Fatalf("desiredPath with server = %q", got)
	}
}

func TestRadioFFmpegArgsPlaylist(t *testing.T) {
	uploadDir := t.TempDir()
	hlsDir := t.TempDir()
	audioDir := filepath.Join(uploadDir, "audio")
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "1700000000-0123456789abcdef.mp3"
	if err := os.WriteFile(filepath.Join(audioDir, name), []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := desiredStream{
		ID:        9,
		Name:      "Radio One",
		Kind:      "radio",
		UploadDir: uploadDir,
		Tracks: []desiredTrack{
			{Position: 1, Title: "First", SourceURL: "/uploads/audio/" + name},
			{Position: 2, Title: "Second", SourceURL: "https://example.com/second.mp3"},
		},
	}
	args, dirs, err := ffmpegArgsForStream(d, hlsDir)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	playlist := filepath.Join(hlsDir, "radio", "9", "playlist.txt")
	for _, want := range []string{
		"-re", "-stream_loop -1", "-f concat", "-safe 0", "-i " + playlist,
		"-vn", "-c:a aac", "-b:a 128k", "-f hls", "index.m3u8",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("radio args %q missing %q", joined, want)
		}
	}
	body, err := os.ReadFile(playlist)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	wantLocal := "file '" + filepath.Join(audioDir, name) + "'"
	if !strings.Contains(text, wantLocal) {
		t.Errorf("playlist %q missing %q", text, wantLocal)
	}
	if !strings.Contains(text, "file 'https://example.com/second.mp3'") {
		t.Errorf("playlist %q missing remote track", text)
	}
	if len(dirs) != 1 || dirs[0] != filepath.Join(hlsDir, "live", "9") {
		t.Errorf("radio output dirs = %v", dirs)
	}
}

func TestRadioFFmpegArgsSingleLiveSource(t *testing.T) {
	hlsDir := t.TempDir()
	d := desiredStream{
		ID:        11,
		Kind:      "radio",
		SourceURL: "https://example.com/radio.mp3",
		UploadDir: t.TempDir(),
	}
	args, dirs, err := ffmpegArgsForStream(d, hlsDir)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-i https://example.com/radio.mp3") {
		t.Errorf("single live radio source not passed through: %q", joined)
	}
	if strings.Contains(joined, "-f concat") || strings.Contains(joined, "-stream_loop") {
		t.Errorf("single live radio source should not use concat loop: %q", joined)
	}
	if len(dirs) != 1 || dirs[0] != filepath.Join(hlsDir, "live", "11") {
		t.Errorf("radio output dirs = %v", dirs)
	}
}

func TestRadioSourceResolution(t *testing.T) {
	uploadDir := "/var/lib/xtream/uploads"
	cases := []struct {
		source string
		want   string
	}{
		{"/uploads/audio/1700000000-0123456789abcdef.mp3", filepath.Join(uploadDir, "audio", "1700000000-0123456789abcdef.mp3")},
		{"http://192.168.0.110:8090/uploads/audio/1700000000-0123456789abcdef.mp3", filepath.Join(uploadDir, "audio", "1700000000-0123456789abcdef.mp3")},
		{"https://example.com/a.mp3", "https://example.com/a.mp3"},
		{"C:\\audio\\a.mp3", "C:\\audio\\a.mp3"},
	}
	for _, tc := range cases {
		if got := resolveRadioSource(uploadDir, tc.source); got != tc.want {
			t.Errorf("resolveRadioSource(%q) = %q, want %q", tc.source, got, tc.want)
		}
	}
	if got := resolveRadioSource(uploadDir, "/uploads/audio/../../etc/passwd"); got != "" {
		t.Errorf("path traversal should resolve empty, got %q", got)
	}
	// A station with no tracks and no source must fail with a clear error.
	if _, _, err := radioFFmpegArgs(desiredStream{ID: 3, Kind: "radio", UploadDir: uploadDir}, "/hls"); err == nil {
		t.Error("expected error for empty radio station")
	}
}

func stubRadioTranscode(t *testing.T, sources *[]string, failOn string) {
	t.Helper()
	orig := runRadioTranscode
	t.Cleanup(func() { runRadioTranscode = orig })
	runRadioTranscode = func(ctx context.Context, ffmpegBin string, args []string) (string, error) {
		src := ""
		for i, a := range args {
			if a == "-i" && i+1 < len(args) {
				src = args[i+1]
			}
		}
		if src == "" {
			return "", fmt.Errorf("missing -i in %v", args)
		}
		if failOn != "" && src == failOn {
			return "decode failed", fmt.Errorf("exit status 1")
		}
		if err := os.WriteFile(args[len(args)-1], []byte("normalized:"+src), 0o644); err != nil {
			return "", err
		}
		if sources != nil {
			*sources = append(*sources, src)
		}
		return "", nil
	}
}

func TestPrepareRadioDesiredNormalizesPlaylist(t *testing.T) {
	uploadDir := t.TempDir()
	hlsDir := t.TempDir()
	audioDir := filepath.Join(uploadDir, "audio")
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(audioDir, "1700000000-0123456789abcdef.mp3")
	second := filepath.Join(audioDir, "1700000001-fedcba9876543210.wav")
	if err := os.WriteFile(first, []byte("mp3-one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("wav-two"), 0o644); err != nil {
		t.Fatal(err)
	}
	var transcoded []string
	stubRadioTranscode(t, &transcoded, "")

	d := desiredStream{
		ID:        5,
		Name:      "Mixed Radio",
		Kind:      "radio",
		UploadDir: uploadDir,
		Tracks: []desiredTrack{
			{Position: 1, Title: "One", SourceURL: "/uploads/audio/1700000000-0123456789abcdef.mp3"},
			{Position: 2, Title: "Two", SourceURL: "/uploads/audio/1700000001-fedcba9876543210.wav"},
			{Position: 3, Title: "Remote", SourceURL: "https://example.com/track.mp3"},
		},
	}
	prepared, err := prepareRadioDesired(context.Background(), d, hlsDir, "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{first, second, "https://example.com/track.mp3"}
	if len(transcoded) != len(wantOrder) {
		t.Fatalf("transcoded = %v, want %v", transcoded, wantOrder)
	}
	for i := range wantOrder {
		if transcoded[i] != wantOrder[i] {
			t.Errorf("transcode order[%d] = %q, want %q", i, transcoded[i], wantOrder[i])
		}
	}
	cacheDir := filepath.Join(hlsDir, "radio", "cache")
	if len(prepared.Tracks) != 3 {
		t.Fatalf("prepared tracks = %+v", prepared.Tracks)
	}
	for i, tr := range prepared.Tracks {
		if tr.Position != i+1 {
			t.Errorf("track[%d] position = %d", i, tr.Position)
		}
		if filepath.Dir(tr.SourceURL) != cacheDir || filepath.Ext(tr.SourceURL) != ".aac" {
			t.Errorf("track[%d] source = %q, want cached .aac in %q", i, tr.SourceURL, cacheDir)
		}
		if _, err := os.Stat(tr.SourceURL); err != nil {
			t.Errorf("cached track[%d] missing: %v", i, err)
		}
	}

	args, dirs, err := ffmpegArgsForStream(prepared, hlsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) != 1 || dirs[0] != filepath.Join(hlsDir, "live", "5") {
		t.Errorf("dirs = %v", dirs)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-stream_loop -1", "-f concat", "-safe 0"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args %q missing %q", joined, want)
		}
	}
	body, err := os.ReadFile(filepath.Join(hlsDir, "radio", "5", "playlist.txt"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, tr := range prepared.Tracks {
		if !strings.Contains(text, "file '"+tr.SourceURL+"'") {
			t.Errorf("playlist %q missing normalized source %q", text, tr.SourceURL)
		}
	}
	if strings.Contains(text, ".mp3") || strings.Contains(text, ".wav") {
		t.Errorf("playlist should only reference normalized cache files: %q", text)
	}

	// A second preparation with unchanged uploads reuses the cache.
	transcoded = nil
	prepared2, err := prepareRadioDesired(context.Background(), d, hlsDir, "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	if len(transcoded) != 0 {
		t.Errorf("expected cached tracks, transcoded %v", transcoded)
	}
	for i := range prepared.Tracks {
		if prepared2.Tracks[i].SourceURL != prepared.Tracks[i].SourceURL {
			t.Errorf("cache path changed for track %d", i)
		}
	}
}

func TestPrepareRadioDesiredLivePassThrough(t *testing.T) {
	called := false
	orig := runRadioTranscode
	t.Cleanup(func() { runRadioTranscode = orig })
	runRadioTranscode = func(ctx context.Context, ffmpegBin string, args []string) (string, error) {
		called = true
		return "", nil
	}
	d := desiredStream{ID: 7, Kind: "radio", SourceURL: "https://example.com/radio.mp3", UploadDir: t.TempDir()}
	prepared, err := prepareRadioDesired(context.Background(), d, t.TempDir(), "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("single live source must not be transcoded")
	}
	if prepared.SourceURL != d.SourceURL || len(prepared.Tracks) != 0 {
		t.Errorf("single live source changed: %+v", prepared)
	}
	if radioNeedsPlaylist(radioSources(d)) {
		t.Error("single live source should not use a playlist")
	}
}

func TestPrepareRadioDesiredErrors(t *testing.T) {
	hlsDir := t.TempDir()
	if _, err := prepareRadioDesired(context.Background(), desiredStream{ID: 8, Kind: "radio", UploadDir: t.TempDir()}, hlsDir, "ffmpeg"); err == nil {
		t.Error("expected error for empty station")
	}
	uploadDir := t.TempDir()
	audioDir := filepath.Join(uploadDir, "audio")
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(audioDir, "good.mp3")
	bad := filepath.Join(audioDir, "bad.mp3")
	if err := os.WriteFile(good, []byte("good"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	stubRadioTranscode(t, nil, bad)
	d := desiredStream{
		ID: 8, Kind: "radio", UploadDir: uploadDir,
		Tracks: []desiredTrack{
			{Position: 1, SourceURL: "/uploads/audio/good.mp3"},
			{Position: 2, SourceURL: "/uploads/audio/bad.mp3"},
		},
	}
	if _, err := prepareRadioDesired(context.Background(), d, hlsDir, "ffmpeg"); err == nil || !strings.Contains(err.Error(), "decode failed") {
		t.Fatalf("prepare error = %v", err)
	}
	if _, err := prepareRadioDesired(context.Background(), desiredStream{
		ID: 8, Kind: "radio", UploadDir: uploadDir,
		Tracks: []desiredTrack{{SourceURL: "/uploads/audio/missing.mp3"}},
	}, hlsDir, "ffmpeg"); err == nil {
		t.Error("expected error for missing upload")
	}
}

func TestAgentRadioPrepFailureSchedulesRetry(t *testing.T) {
	uploadDir := t.TempDir()
	audioDir := filepath.Join(uploadDir, "audio")
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(audioDir, "broken.mp3")
	if err := os.WriteFile(src, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	stubRadioTranscode(t, nil, src)

	a := &agent{
		cfg:   config{HLSDir: t.TempDir(), UploadDir: uploadDir, FFmpegBin: "ffmpeg"},
		procs: make(map[int64]*processInfo),
	}
	p := &processInfo{
		streamID: 5, name: "Broken Radio", status: "starting",
		desired: desiredStream{ID: 5, Kind: "radio", UploadDir: uploadDir, Tracks: []desiredTrack{{SourceURL: "/uploads/audio/broken.mp3"}}},
	}
	a.procs[5] = p
	a.startRadioPrep(p)
	waitFor(t, 3*time.Second, func() bool {
		a.pollExits(time.Now())
		return p.prepDone == nil && p.status == "error"
	})
	if !strings.Contains(p.lastError, "radio prep:") || !strings.Contains(p.lastError, "decode failed") {
		t.Errorf("lastError = %q", p.lastError)
	}
	if p.nextStart.IsZero() || p.restarts != 1 {
		t.Errorf("retry not scheduled: nextStart=%v restarts=%d", p.nextStart, p.restarts)
	}
}

func TestAgentRadioPrepLaunchesFFmpeg(t *testing.T) {
	uploadDir := t.TempDir()
	audioDir := filepath.Join(uploadDir, "audio")
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(audioDir, "a.mp3"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(audioDir, "b.mp3"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	var transcoded []string
	stubRadioTranscode(t, &transcoded, "")

	hlsDir := t.TempDir()
	a := &agent{
		cfg:   config{HLSDir: hlsDir, UploadDir: uploadDir, FFmpegBin: "xtream-missing-ffmpeg"},
		procs: make(map[int64]*processInfo),
	}
	p := &processInfo{
		streamID: 6, name: "Ready Radio", status: "starting",
		desired: desiredStream{
			ID: 6, Kind: "radio", UploadDir: uploadDir,
			Tracks: []desiredTrack{
				{Position: 1, SourceURL: "/uploads/audio/a.mp3"},
				{Position: 2, SourceURL: "/uploads/audio/b.mp3"},
			},
		},
	}
	a.procs[6] = p
	a.startRadioPrep(p)
	waitFor(t, 3*time.Second, func() bool {
		a.pollExits(time.Now())
		return p.prepDone == nil && p.status == "error"
	})
	if !strings.Contains(p.lastError, "could not start ffmpeg") {
		t.Errorf("lastError = %q, want ffmpeg start failure after preparation", p.lastError)
	}
	if len(transcoded) != 2 {
		t.Errorf("transcoded = %v", transcoded)
	}
	if _, err := os.Stat(filepath.Join(hlsDir, "radio", "6", "playlist.txt")); err != nil {
		t.Errorf("playlist not written: %v", err)
	}
	if info, err := os.Stat(filepath.Join(hlsDir, "live", "6")); err != nil || !info.IsDir() {
		t.Errorf("live output dir not prepared: %v", err)
	}
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestTelemetryParsers(t *testing.T) {
	stat := "cpu  100 20 30 800 50 0 0 0 0 0\ncpu0 1 2 3 4\n"
	idle, total, ok := parseProcStat(stat)
	if !ok || idle != 850 || total != 1000 {
		t.Fatalf("parseProcStat = (%d, %d, %v), want (850, 1000, true)", idle, total, ok)
	}
	if got := parseLoadavg("0.42 0.30 0.20 1/100 1234"); got != 0.42 {
		t.Fatalf("parseLoadavg = %v", got)
	}
	mem := "MemTotal:       1000 kB\nMemFree: 100 kB\nMemAvailable:   250 kB\nBuffers: 50 kB\nCached: 100 kB\n"
	if got := parseMeminfo(mem); got != 75 {
		t.Fatalf("parseMeminfo = %v, want 75", got)
	}
	fallback := "MemTotal: 1000 kB\nMemFree: 100 kB\nBuffers: 50 kB\nCached: 150 kB\n"
	if got := parseMeminfo(fallback); got != 70 {
		t.Fatalf("parseMeminfo fallback = %v, want 70", got)
	}
	netdev := "Inter-|   Receive\n face |bytes packets\n  eth0: 1000 10 0 0 0 0 0 0 2000 20 0 0 0 0 0 0\n    lo: 9999 1 0 0 0 0 0 0 9999 1 0 0 0 0 0 0\n"
	rx, tx, ok := parseNetDev(netdev)
	if !ok || rx != 1000 || tx != 2000 {
		t.Fatalf("parseNetDev = (%d, %d, %v), want (1000, 2000, true)", rx, tx, ok)
	}
}

func TestTelemetrySampleComputesDeltas(t *testing.T) {
	c := &telemetryCollector{maxStreams: 12}
	// Seed previous sample manually (no /proc dependency).
	c.hasCPU, c.prevIdle, c.prevTotal = true, 800, 1000
	c.hasNet, c.prevRx, c.prevTx = true, 1000, 2000
	c.prevNetAt = time.Now().Add(-1 * time.Second)
	// Without /proc on Windows the sample must still be safe and include limits.
	out := c.sample(time.Now())
	if out.MaxStreams != 12 {
		t.Fatalf("max streams = %d, want 12", out.MaxStreams)
	}
	if out.CPUPercent < 0 || out.CPUPercent > 100 || out.MemPercent < 0 || out.MemPercent > 100 {
		t.Fatalf("percent out of range: %+v", out)
	}
}
