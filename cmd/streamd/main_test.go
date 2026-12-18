package main

import (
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
