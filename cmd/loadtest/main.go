// Command loadtest drives concurrent legacy-client traffic against a running
// Xtream Rebuild deployment and reports throughput, latency percentiles and
// status-code distribution.
//
// It is intentionally dependency-free so it can run from a laptop or from the
// server itself:
//
//	go run ./cmd/loadtest -base http://127.0.0.1:8080 \
//	  -user demo_viewer -pass demo-pass-123 -concurrency 500 -duration 60s
//
// The tool exits with code 1 when the error rate exceeds -max-error-rate and
// with code 2 on invalid usage or a transport failure that prevented all work.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type options struct {
	base         string
	user         string
	pass         string
	mode         string
	concurrency  int
	requests     int64
	duration     time.Duration
	timeout      time.Duration
	insecure     bool
	jsonOut      bool
	maxErrorRate float64
}

type latencySummary struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Max float64 `json:"max"`
}

type summary struct {
	Target          string           `json:"target"`
	Mode            string           `json:"mode"`
	Concurrency     int              `json:"concurrency"`
	DurationSeconds float64          `json:"duration_seconds"`
	Requests        int64            `json:"requests"`
	Success         int64            `json:"success"`
	Failed          int64            `json:"failed"`
	ErrorRate       float64          `json:"error_rate"`
	RequestsPerSec  float64          `json:"requests_per_second"`
	LatencyMS       latencySummary   `json:"latency_ms"`
	StatusCodes     map[string]int64 `json:"status_codes"`
	Errors          map[string]int64 `json:"errors,omitempty"`
}

func main() {
	opts, err := parseFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		flag.Usage()
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sum, err := run(ctx, opts, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(2)
	}
	if opts.jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(sum); err != nil {
			fmt.Fprintln(os.Stderr, "loadtest: encode summary:", err)
			os.Exit(2)
		}
	}
	if sum.Requests == 0 {
		fmt.Fprintln(os.Stderr, "loadtest: no requests completed")
		os.Exit(2)
	}
	if sum.ErrorRate > opts.maxErrorRate {
		os.Exit(1)
	}
}

func parseFlags(args []string) (options, error) {
	var opts options
	fs := flag.NewFlagSet("loadtest", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&opts.base, "base", "http://127.0.0.1:8080", "base URL of the edge or API")
	fs.StringVar(&opts.user, "user", "", "subscriber username (not needed for -mode health)")
	fs.StringVar(&opts.pass, "pass", "", "subscriber password (not needed for -mode health)")
	fs.StringVar(&opts.mode, "mode", "mixed", "traffic mix: player, playlist, mixed or health")
	fs.IntVar(&opts.concurrency, "concurrency", 100, "number of concurrent workers")
	fs.Int64Var(&opts.requests, "requests", 0, "total requests to send (0 = until -duration)")
	fs.DurationVar(&opts.duration, "duration", 30*time.Second, "test duration when -requests is 0")
	fs.DurationVar(&opts.timeout, "timeout", 15*time.Second, "per-request timeout")
	fs.BoolVar(&opts.insecure, "insecure", false, "skip TLS certificate verification")
	fs.BoolVar(&opts.jsonOut, "json", false, "print the summary as JSON")
	fs.Float64Var(&opts.maxErrorRate, "max-error-rate", 0.01, "exit 1 when failed/total exceeds this ratio")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), `Usage: loadtest [flags]

Examples:
  loadtest -base http://127.0.0.1:8080 -user demo_viewer -pass demo-pass-123 \
    -mode mixed -concurrency 500 -duration 60s
  loadtest -base https://iptv.example.com -user u -pass p -requests 10000 -concurrency 200

`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	if fs.NArg() > 0 {
		return opts, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if opts.base == "" {
		return opts, errors.New("-base is required")
	}
	u, err := url.Parse(opts.base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return opts, fmt.Errorf("invalid -base %q", opts.base)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return opts, fmt.Errorf("unsupported -base scheme %q", u.Scheme)
	}
	switch opts.mode {
	case "player", "playlist", "mixed":
		if opts.user == "" || opts.pass == "" {
			return opts, fmt.Errorf("-mode %s requires -user and -pass", opts.mode)
		}
	case "health":
	default:
		return opts, fmt.Errorf("unknown -mode %q (want player, playlist, mixed or health)", opts.mode)
	}
	if opts.concurrency < 1 {
		return opts, errors.New("-concurrency must be at least 1")
	}
	if opts.requests < 0 {
		return opts, errors.New("-requests cannot be negative")
	}
	if opts.requests == 0 && opts.duration <= 0 {
		return opts, errors.New("set -requests or a positive -duration")
	}
	if opts.timeout <= 0 {
		return opts, errors.New("-timeout must be positive")
	}
	if opts.maxErrorRate < 0 || opts.maxErrorRate > 1 {
		return opts, errors.New("-max-error-rate must be between 0 and 1")
	}
	opts.base = strings.TrimRight(opts.base, "/")
	return opts, nil
}

func run(ctx context.Context, opts options, out io.Writer) (summary, error) {
	client := newClient(opts)
	targets, err := buildTargets(opts)
	if err != nil {
		return summary{}, err
	}
	if err := probe(ctx, client, opts, targets); err != nil {
		return summary{}, err
	}

	runCtx := ctx
	var deadline time.Time
	if opts.requests == 0 {
		deadline = time.Now().Add(opts.duration)
	}

	var (
		next     atomic.Int64
		total    atomic.Int64
		success  atomic.Int64
		failed   atomic.Int64
		statusMu sync.Mutex
		statuses = map[int]int64{}
		errMu    sync.Mutex
		errs     = map[string]int64{}
	)
	latencies := make([][]time.Duration, opts.concurrency)
	started := time.Now()

	var wg sync.WaitGroup
	for worker := 0; worker < opts.concurrency; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			local := make([]time.Duration, 0, 256)
			for {
				if runCtx.Err() != nil {
					break
				}
				if opts.requests > 0 {
					if next.Add(1) > opts.requests {
						break
					}
				} else if !time.Now().Before(deadline) {
					break
				}
				target := targets[worker%len(targets)]
				start := time.Now()
				code, err := doRequest(runCtx, client, target, opts.timeout)
				elapsed := time.Since(start)
				local = append(local, elapsed)
				total.Add(1)
				if err == nil && code >= 200 && code < 300 {
					success.Add(1)
				} else {
					failed.Add(1)
				}
				statusMu.Lock()
				if err != nil {
					statuses[0]++
				} else {
					statuses[code]++
				}
				statusMu.Unlock()
				if err != nil {
					msg := err.Error()
					if len(msg) > 160 {
						msg = msg[:160]
					}
					errMu.Lock()
					if _, ok := errs[msg]; ok || len(errs) < 20 {
						errs[msg]++
					} else {
						errs["other"]++
					}
					errMu.Unlock()
				}
			}
			latencies[worker] = local
		}(worker)
	}
	wg.Wait()
	elapsed := time.Since(started)

	all := make([]time.Duration, 0, total.Load())
	for _, local := range latencies {
		all = append(all, local...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })

	statusOut := make(map[string]int64, len(statuses))
	for code, n := range statuses {
		statusOut[fmt.Sprintf("%d", code)] = n
	}
	errOut := make(map[string]int64, len(errs))
	for msg, n := range errs {
		errOut[msg] = n
	}
	sum := summary{
		Target:          opts.base,
		Mode:            opts.mode,
		Concurrency:     opts.concurrency,
		DurationSeconds: elapsed.Seconds(),
		Requests:        total.Load(),
		Success:         success.Load(),
		Failed:          failed.Load(),
		StatusCodes:     statusOut,
		Errors:          errOut,
		LatencyMS: latencySummary{
			P50: ms(percentile(all, 50)),
			P95: ms(percentile(all, 95)),
			P99: ms(percentile(all, 99)),
			Max: ms(percentile(all, 100)),
		},
	}
	if sum.Requests > 0 {
		sum.ErrorRate = float64(sum.Failed) / float64(sum.Requests)
		sum.RequestsPerSec = float64(sum.Requests) / elapsed.Seconds()
	}
	if !opts.jsonOut {
		printSummary(out, sum)
	}
	return sum, nil
}

func newClient(opts options) *http.Client {
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        opts.concurrency * 2,
		MaxIdleConnsPerHost: opts.concurrency,
		IdleConnTimeout:     30 * time.Second,
		DisableCompression:  true,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: opts.insecure}, //nolint:gosec // explicit -insecure opt-in
	}
	return &http.Client{Transport: tr, Timeout: opts.timeout}
}

func buildTargets(opts options) ([]string, error) {
	base, err := url.Parse(opts.base)
	if err != nil {
		return nil, err
	}
	q := base.Query()
	q.Set("username", opts.user)
	q.Set("password", opts.pass)
	player := *base
	player.Path = "/player_api.php"
	player.RawQuery = q.Encode()
	playerQ := player.Query()
	playerQ.Set("action", "get_live_streams")
	player.RawQuery = playerQ.Encode()

	playlist := *base
	playlist.Path = "/get.php"
	pq := playlist.Query()
	pq.Set("username", opts.user)
	pq.Set("password", opts.pass)
	pq.Set("type", "m3u_plus")
	pq.Set("output", "ts")
	playlist.RawQuery = pq.Encode()

	health := *base
	health.Path = "/healthz"
	health.RawQuery = ""

	switch opts.mode {
	case "player":
		return []string{player.String()}, nil
	case "playlist":
		return []string{playlist.String()}, nil
	case "health":
		return []string{health.String()}, nil
	case "mixed":
		return []string{player.String(), playlist.String()}, nil
	default:
		return nil, fmt.Errorf("unknown mode %q", opts.mode)
	}
}

// probe validates the supplied credentials once before the timed run so a bad
// password cannot masquerade as a successful load test (player_api.php returns
// HTTP 200 with auth=0 for rejected credentials).
func probe(ctx context.Context, client *http.Client, opts options, targets []string) error {
	if opts.mode == "health" {
		return nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, opts.timeout)
	defer cancel()
	probeTarget := targets[0]
	// The load target for player mode includes action=get_live_streams; the
	// auth probe needs the bare player_api.php response (user_info.auth).
	if u, err := url.Parse(probeTarget); err == nil && u.Query().Get("action") != "" {
		q := u.Query()
		q.Del("action")
		u.RawQuery = q.Encode()
		probeTarget = u.String()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, probeTarget, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "xtream-loadtest/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", probeTarget, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("probe %s returned HTTP %d; check subscriber credentials and flood limits", probeTarget, resp.StatusCode)
	}
	if opts.mode == "playlist" {
		return nil
	}
	var out struct {
		UserInfo struct {
			Auth int `json:"auth"`
		} `json:"user_info"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("decode player_api.php probe: %w", err)
	}
	if out.UserInfo.Auth != 1 {
		return errors.New("player_api.php rejected the subscriber credentials (auth=0)")
	}
	return nil
}

func doRequest(ctx context.Context, client *http.Client, target string, timeout time.Duration) (int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "xtream-loadtest/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	// Drain a bounded amount so connections can be reused.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	idx := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func ms(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000.0
}

func printSummary(out io.Writer, sum summary) {
	fmt.Fprintf(out, "target:      %s\n", sum.Target)
	fmt.Fprintf(out, "mode:        %s (concurrency %d)\n", sum.Mode, sum.Concurrency)
	fmt.Fprintf(out, "requests:    %d in %.2fs (%.1f req/s)\n", sum.Requests, sum.DurationSeconds, sum.RequestsPerSec)
	fmt.Fprintf(out, "success:     %d (%.2f%%)\n", sum.Success, percent(sum.Success, sum.Requests))
	fmt.Fprintf(out, "failed:      %d (%.2f%%)\n", sum.Failed, percent(sum.Failed, sum.Requests))
	fmt.Fprintf(out, "latency:     p50=%.1fms p95=%.1fms p99=%.1fms max=%.1fms\n",
		sum.LatencyMS.P50, sum.LatencyMS.P95, sum.LatencyMS.P99, sum.LatencyMS.Max)
	codes := make([]string, 0, len(sum.StatusCodes))
	for code := range sum.StatusCodes {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	parts := make([]string, 0, len(codes))
	for _, code := range codes {
		parts = append(parts, fmt.Sprintf("%s=%d", code, sum.StatusCodes[code]))
	}
	fmt.Fprintf(out, "statuses:    %s\n", strings.Join(parts, " "))
	if len(sum.Errors) > 0 {
		msgs := make([]string, 0, len(sum.Errors))
		for msg := range sum.Errors {
			msgs = append(msgs, msg)
		}
		sort.Strings(msgs)
		for _, msg := range msgs {
			fmt.Fprintf(out, "error:       %s (%d)\n", msg, sum.Errors[msg])
		}
	}
}

func percent(n, total int64) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) * 100 / float64(total)
}
