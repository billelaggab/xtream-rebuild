package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

type config struct {
	APIURL            string
	InternalToken     string
	HLSDir            string
	FFmpegBin         string
	PollInterval      time.Duration
	HeartbeatInterval time.Duration
	OnDemandIdle      time.Duration
	MaxStreams        int
	ServerID          int64
	Version           string
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
			return n
		}
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n >= 0 {
			return n
		}
	}
	return fallback
}

func loadConfig() config {
	return config{
		APIURL:            strings.TrimRight(env("API_URL", "http://api:8080"), "/"),
		InternalToken:     env("INTERNAL_TOKEN", "dev-internal-token"),
		HLSDir:            env("HLS_DIR", "/var/lib/xtream/hls"),
		FFmpegBin:         env("FFMPEG_BIN", "ffmpeg"),
		PollInterval:      envDuration("POLL_INTERVAL", 2*time.Second),
		HeartbeatInterval: envDuration("HEARTBEAT_INTERVAL", 10*time.Second),
		OnDemandIdle:      envDuration("ON_DEMAND_IDLE_TIMEOUT", 30*time.Second),
		MaxStreams:        envInt("MAX_STREAMS", 0),
		ServerID:          envInt64("SERVER_ID", 0),
		Version:           "0.3.0",
	}
}

// ---------------------------------------------------------------------------
// Control-plane client
// ---------------------------------------------------------------------------

type desiredTranscodeProfile struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	VideoCodec       string `json:"video_codec"`
	AudioCodec       string `json:"audio_codec"`
	VideoBitrateKbps int    `json:"video_bitrate_kbps"`
	AudioBitrateKbps int    `json:"audio_bitrate_kbps"`
	Width            int    `json:"width"`
	Height           int    `json:"height"`
	Preset           string `json:"preset"`
}

type desiredStream struct {
	ID                 int64                    `json:"id"`
	Name               string                   `json:"name"`
	SourceURL          string                   `json:"source_url"`
	ServerID           int64                    `json:"server_id"`
	TranscodeProfileID *int64                   `json:"transcode_profile_id,omitempty"`
	TranscodeProfile   *desiredTranscodeProfile `json:"transcode_profile,omitempty"`
	OnDemand           bool                     `json:"on_demand"`
	TVArchive          bool                     `json:"tv_archive"`
	TVArchiveDuration  int                      `json:"tv_archive_duration"`
}

type desiredResponse struct {
	ServerID int64           `json:"server_id"`
	Streams  []desiredStream `json:"streams"`
}

type heartbeatProcess struct {
	StreamID     int64      `json:"stream_id"`
	PID          int        `json:"pid"`
	Status       string     `json:"status"`
	LastError    *string    `json:"last_error"`
	StartedAt    *time.Time `json:"started_at"`
	RestartCount int        `json:"restart_count"`
	BitrateKbps  int        `json:"bitrate_kbps"`
	Source       string     `json:"source"`
}

type heartbeatRequest struct {
	ServerID      int64              `json:"server_id"`
	Version       string             `json:"version"`
	Processes     []heartbeatProcess `json:"processes"`
	CPUPercent    float64            `json:"cpu_percent"`
	LoadAvg       float64            `json:"load_avg"`
	MemPercent    float64            `json:"mem_percent"`
	NetMbps       float64            `json:"net_mbps"`
	ActiveStreams int                `json:"active_streams"`
	ActiveClients int                `json:"active_clients"`
	AgentVersion  string             `json:"agent_version"`
	MaxStreams    int                `json:"max_streams"`
}

type apiClient struct {
	baseURL  string
	token    string
	serverID int64
	http     *http.Client
}

func newAPIClient(baseURL, token string, serverID int64) *apiClient {
	return &apiClient{
		baseURL:  baseURL,
		token:    token,
		serverID: serverID,
		http:     &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *apiClient) doJSON(ctx context.Context, method, path string, body any, dst any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-Internal-Token", c.token)
	if c.serverID > 0 {
		req.Header.Set("X-Server-Id", strconv.FormatInt(c.serverID, 10))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if dst != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst)
	}
	return nil
}

func (c *apiClient) desiredPath() string {
	if c.serverID > 0 {
		return "/internal/streamd/desired?server_id=" + strconv.FormatInt(c.serverID, 10)
	}
	return "/internal/streamd/desired"
}

func (c *apiClient) desired(ctx context.Context) (desiredResponse, error) {
	var out desiredResponse
	err := c.doJSON(ctx, http.MethodGet, c.desiredPath(), nil, &out)
	return out, err
}

func (c *apiClient) heartbeat(ctx context.Context, req heartbeatRequest) error {
	return c.doJSON(ctx, http.MethodPost, "/internal/streamd/heartbeat", req, nil)
}

// ---------------------------------------------------------------------------
// FFmpeg process management
// ---------------------------------------------------------------------------

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func newTailBuffer(max int) *tailBuffer {
	return &tailBuffer{max: max}
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.max:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(string(b.buf))
}

type processInfo struct {
	streamID  int64
	name      string
	desired   desiredStream
	cmd       *exec.Cmd
	pid       int
	status    string
	lastError string
	startedAt time.Time
	exited    chan error
	stderr    *tailBuffer
	restarts  int
	nextStart time.Time
	stopping  bool
}

const maxRestartDelay = 60 * time.Second

func isLiveSource(source string) bool {
	lower := strings.ToLower(source)
	for _, prefix := range []string{"http://", "https://", "rtsp://", "rtmp://", "udp://", "rtp://", "srt://"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func codecOrDefault(v, def string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	return v
}

// transcodeArgs returns the codec options applied to each HLS output.
// Without a profile the source is copied untouched.
func transcodeArgs(profile *desiredTranscodeProfile) []string {
	if profile == nil {
		return []string{"-c", "copy"}
	}
	args := []string{"-c:v", codecOrDefault(profile.VideoCodec, "libx264")}
	if p := strings.TrimSpace(profile.Preset); p != "" {
		args = append(args, "-preset", p)
	}
	if profile.VideoBitrateKbps > 0 {
		rate := strconv.Itoa(profile.VideoBitrateKbps) + "k"
		args = append(args, "-b:v", rate, "-maxrate", rate, "-bufsize", strconv.Itoa(profile.VideoBitrateKbps*2)+"k")
	}
	if profile.Width > 0 && profile.Height > 0 {
		args = append(args, "-vf", fmt.Sprintf("scale=%d:%d", profile.Width, profile.Height))
	}
	args = append(args, "-c:a", codecOrDefault(profile.AudioCodec, "aac"))
	if profile.AudioBitrateKbps > 0 {
		args = append(args, "-b:a", strconv.Itoa(profile.AudioBitrateKbps)+"k")
	}
	return args
}

func hlsOutputArgs(dir string, listSize int) []string {
	return []string{
		"-f", "hls",
		"-hls_time", "4",
		"-hls_list_size", strconv.Itoa(listSize),
		"-hls_flags", "delete_segments+independent_segments+omit_endlist",
		"-hls_segment_filename", filepath.Join(dir, "seg_%05d.ts"),
		filepath.Join(dir, "index.m3u8"),
	}
}

// ffmpegArgsForStream builds the FFmpeg argv for a desired stream: a live HLS
// output plus an optional timeshift/archive HLS output for TV Archive.
func ffmpegArgsForStream(d desiredStream, hlsDir string) ([]string, []string, error) {
	if strings.TrimSpace(d.SourceURL) == "" {
		return nil, nil, fmt.Errorf("stream %d has no source_url", d.ID)
	}
	liveDir := filepath.Join(hlsDir, "live", strconv.FormatInt(d.ID, 10))
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostdin", "-y"}
	if !isLiveSource(d.SourceURL) {
		args = append(args, "-re")
	}
	args = append(args, "-i", d.SourceURL)
	args = append(args, transcodeArgs(d.TranscodeProfile)...)
	args = append(args, hlsOutputArgs(liveDir, 6)...)
	dirs := []string{liveDir}

	if d.TVArchive {
		days := d.TVArchiveDuration
		if days <= 0 {
			days = 1
		}
		if days > 30 {
			days = 30
		}
		segments := days * 86400 / 4 // 4s per segment
		archiveDir := filepath.Join(hlsDir, "timeshift", strconv.FormatInt(d.ID, 10))
		args = append(args, transcodeArgs(d.TranscodeProfile)...)
		args = append(args, hlsOutputArgs(archiveDir, segments)...)
		dirs = append(dirs, archiveDir)
	}
	return args, dirs, nil
}

func ffmpegArgs(streamID int64, source, hlsDir string) ([]string, string, error) {
	args, dirs, err := ffmpegArgsForStream(desiredStream{ID: streamID, SourceURL: source}, hlsDir)
	if err != nil {
		return nil, "", err
	}
	return args, dirs[0], nil
}

func (a *agent) startProcess(p *processInfo) {
	args, dirs, err := ffmpegArgsForStream(p.desired, a.cfg.HLSDir)
	if err != nil {
		p.status = "error"
		p.lastError = err.Error()
		return
	}
	for _, dir := range dirs {
		if err := os.RemoveAll(dir); err != nil {
			p.status = "error"
			p.lastError = "could not clean hls dir: " + err.Error()
			return
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			p.status = "error"
			p.lastError = "could not create hls dir: " + err.Error()
			return
		}
	}

	cmd := exec.Command(a.cfg.FFmpegBin, args...)
	stderr := newTailBuffer(4096)
	cmd.Stdout = io.Discard
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		p.cmd = nil
		p.pid = 0
		p.status = "error"
		p.lastError = "could not start ffmpeg: " + err.Error()
		p.restarts++
		p.scheduleRetry()
		return
	}
	exited := make(chan error, 1)
	go func() {
		exited <- cmd.Wait()
	}()

	p.cmd = cmd
	p.pid = cmd.Process.Pid
	p.status = "running"
	p.lastError = ""
	p.startedAt = time.Now().UTC()
	p.exited = exited
	p.stderr = stderr
	p.stopping = false
	p.nextStart = time.Time{}
	log.Printf("stream %d (%s): started ffmpeg pid=%d", p.streamID, p.name, p.pid)
}

func (p *processInfo) scheduleRetry() {
	delay := 2 * time.Second
	for i := 1; i < p.restarts && delay < maxRestartDelay; i++ {
		delay *= 2
	}
	if delay > maxRestartDelay {
		delay = maxRestartDelay
	}
	p.nextStart = time.Now().Add(delay)
}

// stopProcess sends SIGTERM and escalates to SIGKILL after a grace period.
func stopProcess(p *processInfo, grace time.Duration) {
	if p.cmd == nil || p.cmd.Process == nil || p.exited == nil {
		p.cmd = nil
		p.pid = 0
		p.status = "stopped"
		return
	}
	p.stopping = true
	if p.status == "running" || p.status == "starting" {
		if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			_ = p.cmd.Process.Kill()
		}
		select {
		case <-p.exited:
		case <-time.After(grace):
			_ = p.cmd.Process.Kill()
			select {
			case <-p.exited:
			case <-time.After(2 * time.Second):
			}
		}
	} else {
		// Process already exited; drain the channel if needed.
		select {
		case <-p.exited:
		default:
		}
	}
	log.Printf("stream %d (%s): stopped ffmpeg pid=%d", p.streamID, p.name, p.pid)
	p.cmd = nil
	p.pid = 0
	p.status = "stopped"
	p.exited = nil
	p.stopping = false
}

// ---------------------------------------------------------------------------
// Agent reconciliation loop
// ---------------------------------------------------------------------------

type agent struct {
	cfg       config
	api       *apiClient
	procs     map[int64]*processInfo
	desired   map[int64]desiredStream
	telemetry *telemetryCollector
}

func sameDesiredConfig(a, b desiredStream) bool {
	if a.SourceURL != b.SourceURL || a.OnDemand != b.OnDemand ||
		a.TVArchive != b.TVArchive || a.TVArchiveDuration != b.TVArchiveDuration {
		return false
	}
	return reflect.DeepEqual(a.TranscodeProfile, b.TranscodeProfile)
}

// demandPath is the marker written by the API when a client requests an
// on-demand stream. Its mtime is the last time the stream was requested.
func (a *agent) demandPath(streamID int64) string {
	return filepath.Join(a.cfg.HLSDir, "demand", "live", strconv.FormatInt(streamID, 10))
}

func (a *agent) isDemanded(d desiredStream, now time.Time) bool {
	if !d.OnDemand {
		return true
	}
	info, err := os.Stat(a.demandPath(d.ID))
	if err != nil {
		return false
	}
	return now.Sub(info.ModTime()) <= a.cfg.OnDemandIdle
}

// estimateBitrate estimates the current output bitrate from recently written
// HLS segments (segments are 4 seconds long).
func estimateBitrate(dir string, now time.Time) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var bytes int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".ts") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) <= 8*time.Second {
			bytes += info.Size()
		}
	}
	if bytes <= 0 {
		return 0
	}
	return int(bytes * 8 / 4 / 1000)
}

func (a *agent) pollExits(now time.Time) {
	for _, p := range a.procs {
		if p.exited == nil || p.stopping {
			continue
		}
		select {
		case err := <-p.exited:
			p.exited = nil
			p.cmd = nil
			p.pid = 0
			p.restarts++
			p.status = "error"
			msg := "ffmpeg exited"
			if err != nil {
				msg = "ffmpeg exited: " + err.Error()
			}
			if tail := p.stderr.String(); tail != "" {
				msg += ": " + tail
			}
			if len(msg) > 1000 {
				msg = msg[len(msg)-1000:]
			}
			p.lastError = msg
			p.scheduleRetry()
			log.Printf("stream %d (%s): %s (retry at %s)", p.streamID, p.name, p.lastError, p.nextStart.Format(time.RFC3339))
		default:
		}
	}
}

// reapIdle stops on-demand streams whose last client request is older than
// the configured idle timeout.
func (a *agent) reapIdle(now time.Time) {
	for id, p := range a.procs {
		d, ok := a.desired[id]
		if ok && a.isDemanded(d, now) {
			continue
		}
		log.Printf("stream %d (%s): stopping idle on-demand stream", id, p.name)
		stopProcess(p, 5*time.Second)
		delete(a.procs, id)
	}
}

func (a *agent) reconcile(desired []desiredStream) {
	now := time.Now()
	wanted := make(map[int64]desiredStream, len(desired))
	for _, d := range desired {
		wanted[d.ID] = d
	}
	a.desired = wanted

	// Stop processes that are no longer desired or whose on-demand demand expired.
	for id, p := range a.procs {
		d, ok := wanted[id]
		if !ok || !a.isDemanded(d, now) {
			stopProcess(p, 5*time.Second)
			delete(a.procs, id)
		}
	}

	for id, d := range wanted {
		if !a.isDemanded(d, now) {
			continue
		}
		p, exists := a.procs[id]
		if !exists {
			p = &processInfo{streamID: d.ID, name: d.Name, desired: d, status: "starting"}
			a.procs[id] = p
			a.startProcess(p)
			continue
		}
		if !sameDesiredConfig(p.desired, d) {
			log.Printf("stream %d (%s): configuration changed, restarting", id, d.Name)
			stopProcess(p, 5*time.Second)
			p.desired = d
			p.name = d.Name
			p.restarts = 0
			p.nextStart = time.Time{}
			a.startProcess(p)
			continue
		}
		p.desired = d
		if p.name != d.Name {
			p.name = d.Name
		}
		if p.exited == nil && p.status == "error" && !p.nextStart.IsZero() && now.After(p.nextStart) {
			a.startProcess(p)
		}
	}
}

func (a *agent) heartbeatPayload(serverID int64) heartbeatRequest {
	now := time.Now()
	req := heartbeatRequest{
		ServerID:     serverID,
		Version:      a.cfg.Version,
		AgentVersion: a.cfg.Version,
		Processes:    make([]heartbeatProcess, 0, len(a.procs)),
		MaxStreams:   a.cfg.MaxStreams,
	}
	for _, p := range a.procs {
		status := p.status
		if status == "stopped" {
			continue
		}
		var lastErr *string
		if p.lastError != "" {
			msg := p.lastError
			lastErr = &msg
		}
		var startedAt *time.Time
		if !p.startedAt.IsZero() {
			t := p.startedAt
			startedAt = &t
		}
		bitrate := 0
		if status == "running" {
			req.ActiveStreams++
			bitrate = estimateBitrate(filepath.Join(a.cfg.HLSDir, "live", strconv.FormatInt(p.streamID, 10)), now)
		}
		req.Processes = append(req.Processes, heartbeatProcess{
			StreamID:     p.streamID,
			PID:          p.pid,
			Status:       status,
			LastError:    lastErr,
			StartedAt:    startedAt,
			RestartCount: p.restarts,
			BitrateKbps:  bitrate,
			Source:       p.desired.SourceURL,
		})
	}
	// There is no per-client connection counter inside streamd; active
	// streams are used as the client estimate reported to the control plane.
	req.ActiveClients = req.ActiveStreams
	if a.telemetry != nil {
		t := a.telemetry.sample(now)
		req.CPUPercent = t.CPUPercent
		req.LoadAvg = t.LoadAvg
		req.MemPercent = t.MemPercent
		req.NetMbps = t.NetMbps
		if req.MaxStreams == 0 {
			req.MaxStreams = t.MaxStreams
		}
	}
	return req
}

func (a *agent) run(ctx context.Context) {
	serverID := a.cfg.ServerID
	pollTicker := time.NewTicker(a.cfg.PollInterval)
	defer pollTicker.Stop()
	hbTicker := time.NewTicker(a.cfg.HeartbeatInterval)
	defer hbTicker.Stop()
	fineTicker := time.NewTicker(200 * time.Millisecond)
	defer fineTicker.Stop()

	var lastPollErr, lastHBErr string

	doPoll := func() {
		pollCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		resp, err := a.api.desired(pollCtx)
		if err != nil {
			if err.Error() != lastPollErr {
				log.Printf("desired poll failed: %v", err)
				lastPollErr = err.Error()
			}
			return
		}
		lastPollErr = ""
		if serverID == 0 {
			serverID = resp.ServerID
			log.Printf("registered as server id=%d", serverID)
		}
		a.reconcile(resp.Streams)
	}

	doHeartbeat := func() {
		if serverID == 0 {
			return
		}
		hbCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if err := a.api.heartbeat(hbCtx, a.heartbeatPayload(serverID)); err != nil {
			if err.Error() != lastHBErr {
				log.Printf("heartbeat failed: %v", err)
				lastHBErr = err.Error()
			}
			return
		}
		lastHBErr = ""
	}

	doPoll()
	doHeartbeat()

	for {
		select {
		case <-ctx.Done():
			log.Printf("shutting down, stopping %d stream(s)", len(a.procs))
			for _, p := range a.procs {
				stopProcess(p, 5*time.Second)
			}
			return
		case <-fineTicker.C:
			now := time.Now()
			a.pollExits(now)
			a.reapIdle(now)
			// Retry errored streams on schedule without waiting for a poll.
			for _, p := range a.procs {
				if p.exited == nil && p.status == "error" && !p.nextStart.IsZero() && time.Now().After(p.nextStart) {
					a.startProcess(p)
				}
			}
		case <-pollTicker.C:
			doPoll()
		case <-hbTicker.C:
			doHeartbeat()
		}
	}
}

func main() {
	cfg := loadConfig()

	if _, err := exec.LookPath(cfg.FFmpegBin); err != nil {
		log.Fatalf("ffmpeg binary %q not found in PATH: %v", cfg.FFmpegBin, err)
	}
	for _, dir := range []string{
		filepath.Join(cfg.HLSDir, "live"),
		filepath.Join(cfg.HLSDir, "timeshift"),
		filepath.Join(cfg.HLSDir, "demand", "live"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatalf("could not create HLS dir %q: %v", dir, err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a := &agent{
		cfg:       cfg,
		api:       newAPIClient(cfg.APIURL, cfg.InternalToken, cfg.ServerID),
		procs:     make(map[int64]*processInfo),
		desired:   make(map[int64]desiredStream),
		telemetry: newTelemetryCollector(),
	}
	log.Printf("streamd %s starting (api=%s, hls=%s)", cfg.Version, cfg.APIURL, cfg.HLSDir)
	a.run(ctx)
	log.Printf("streamd stopped")
}
