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
	Version           string
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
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

func loadConfig() config {
	return config{
		APIURL:            strings.TrimRight(env("API_URL", "http://api:8080"), "/"),
		InternalToken:     env("INTERNAL_TOKEN", "dev-internal-token"),
		HLSDir:            env("HLS_DIR", "/var/lib/xtream/hls"),
		FFmpegBin:         env("FFMPEG_BIN", "ffmpeg"),
		PollInterval:      envDuration("POLL_INTERVAL", 2*time.Second),
		HeartbeatInterval: envDuration("HEARTBEAT_INTERVAL", 10*time.Second),
		Version:           "0.1.0",
	}
}

// ---------------------------------------------------------------------------
// Control-plane client
// ---------------------------------------------------------------------------

type desiredStream struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SourceURL string `json:"source_url"`
}

type desiredResponse struct {
	ServerID int64           `json:"server_id"`
	Streams  []desiredStream `json:"streams"`
}

type heartbeatProcess struct {
	StreamID  int64      `json:"stream_id"`
	PID       int        `json:"pid"`
	Status    string     `json:"status"`
	LastError *string    `json:"last_error"`
	StartedAt *time.Time `json:"started_at"`
}

type heartbeatRequest struct {
	ServerID  int64              `json:"server_id"`
	Version   string             `json:"version"`
	Processes []heartbeatProcess `json:"processes"`
}

type apiClient struct {
	baseURL string
	token   string
	http    *http.Client
}

func newAPIClient(baseURL, token string) *apiClient {
	return &apiClient{
		baseURL: baseURL,
		token:   token,
		http:    &http.Client{Timeout: 10 * time.Second},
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

func (c *apiClient) desired(ctx context.Context) (desiredResponse, error) {
	var out desiredResponse
	err := c.doJSON(ctx, http.MethodGet, "/internal/streamd/desired", nil, &out)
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
	source    string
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

func ffmpegArgs(streamID int64, source, hlsDir string) ([]string, string, error) {
	dir := filepath.Join(hlsDir, "live", strconv.FormatInt(streamID, 10))
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostdin", "-y"}
	if !isLiveSource(source) {
		args = append(args, "-re")
	}
	args = append(args,
		"-i", source,
		"-c", "copy",
		"-f", "hls",
		"-hls_time", "4",
		"-hls_list_size", "6",
		"-hls_flags", "delete_segments+independent_segments+omit_endlist",
		"-hls_segment_filename", filepath.Join(dir, "seg_%05d.ts"),
		filepath.Join(dir, "index.m3u8"),
	)
	return args, dir, nil
}

func (a *agent) startProcess(p *processInfo) {
	args, dir, err := ffmpegArgs(p.streamID, p.source, a.cfg.HLSDir)
	if err != nil {
		p.status = "error"
		p.lastError = err.Error()
		return
	}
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
	cfg   config
	api   *apiClient
	procs map[int64]*processInfo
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

func (a *agent) reconcile(desired []desiredStream) {
	wanted := make(map[int64]desiredStream, len(desired))
	for _, d := range desired {
		wanted[d.ID] = d
	}

	// Stop processes that are no longer desired.
	for id, p := range a.procs {
		if _, ok := wanted[id]; !ok {
			stopProcess(p, 5*time.Second)
			delete(a.procs, id)
		}
	}

	now := time.Now()
	for id, d := range wanted {
		p, exists := a.procs[id]
		if !exists {
			p = &processInfo{streamID: d.ID, name: d.Name, source: d.SourceURL, status: "starting"}
			a.procs[id] = p
			a.startProcess(p)
			continue
		}
		if p.name != d.Name {
			p.name = d.Name
		}
		if p.source != d.SourceURL {
			log.Printf("stream %d (%s): source changed, restarting", id, d.Name)
			stopProcess(p, 5*time.Second)
			p.source = d.SourceURL
			p.restarts = 0
			p.nextStart = time.Time{}
			a.startProcess(p)
			continue
		}
		if p.exited == nil && p.status == "error" && !p.nextStart.IsZero() && now.After(p.nextStart) {
			a.startProcess(p)
		}
	}
}

func (a *agent) heartbeatPayload(serverID int64) heartbeatRequest {
	req := heartbeatRequest{ServerID: serverID, Version: a.cfg.Version, Processes: make([]heartbeatProcess, 0, len(a.procs))}
	for _, p := range a.procs {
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
		status := p.status
		if status == "stopped" {
			continue
		}
		req.Processes = append(req.Processes, heartbeatProcess{
			StreamID:  p.streamID,
			PID:       p.pid,
			Status:    status,
			LastError: lastErr,
			StartedAt: startedAt,
		})
	}
	return req
}

func (a *agent) run(ctx context.Context) {
	var serverID int64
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
			a.pollExits(time.Now())
			// Retry errored streams on schedule without waiting for a poll.
			if len(a.procs) > 0 {
				for id, p := range a.procs {
					if p.exited == nil && p.status == "error" && !p.nextStart.IsZero() && time.Now().After(p.nextStart) {
						a.startProcess(p)
						_ = id
					}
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
	if err := os.MkdirAll(filepath.Join(cfg.HLSDir, "live"), 0o755); err != nil {
		log.Fatalf("could not create HLS dir %q: %v", cfg.HLSDir, err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a := &agent{
		cfg:   cfg,
		api:   newAPIClient(cfg.APIURL, cfg.InternalToken),
		procs: make(map[int64]*processInfo),
	}
	log.Printf("streamd %s starting (api=%s, hls=%s)", cfg.Version, cfg.APIURL, cfg.HLSDir)
	a.run(ctx)
	log.Printf("streamd stopped")
}
