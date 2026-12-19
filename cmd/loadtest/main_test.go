package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPercentile(t *testing.T) {
	values := []time.Duration{
		10 * time.Millisecond,
		20 * time.Millisecond,
		30 * time.Millisecond,
		40 * time.Millisecond,
		50 * time.Millisecond,
	}
	cases := []struct {
		p    float64
		want time.Duration
	}{
		{50, 30 * time.Millisecond},
		{95, 50 * time.Millisecond},
		{100, 50 * time.Millisecond},
		{0, 10 * time.Millisecond},
	}
	for _, tc := range cases {
		if got := percentile(values, tc.p); got != tc.want {
			t.Errorf("percentile(%v)=%v want %v", tc.p, got, tc.want)
		}
	}
	if got := percentile(nil, 50); got != 0 {
		t.Errorf("percentile(nil)=%v want 0", got)
	}
}

func TestRunHealth(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	}))
	defer srv.Close()

	opts := options{
		base:         srv.URL,
		mode:         "health",
		concurrency:  4,
		requests:     40,
		timeout:      5 * time.Second,
		maxErrorRate: 0,
	}
	sum, err := run(context.Background(), opts, io.Discard)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if sum.Requests != 40 || sum.Success != 40 || sum.Failed != 0 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if hits.Load() != 40 {
		t.Fatalf("server saw %d requests, want 40", hits.Load())
	}
	if sum.StatusCodes["200"] != 40 {
		t.Fatalf("unexpected status distribution: %+v", sum.StatusCodes)
	}
	if sum.LatencyMS.P50 < 0 || sum.LatencyMS.P99 < sum.LatencyMS.P50 {
		t.Fatalf("invalid latency percentiles: %+v", sum.LatencyMS)
	}
}

func TestRunCountsFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()

	opts := options{
		base:         srv.URL,
		mode:         "health",
		concurrency:  2,
		requests:     5,
		timeout:      5 * time.Second,
		maxErrorRate: 0,
	}
	sum, err := run(context.Background(), opts, io.Discard)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if sum.Failed != 5 || sum.Success != 0 || sum.ErrorRate != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if sum.StatusCodes["403"] != 5 {
		t.Fatalf("unexpected status distribution: %+v", sum.StatusCodes)
	}
}

func TestRunRejectsBadPlayerCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"user_info":{"auth":0,"status":"Invalid"}}`)
	}))
	defer srv.Close()

	opts := options{
		base:         srv.URL,
		user:         "bad",
		pass:         "bad",
		mode:         "player",
		concurrency:  2,
		requests:     5,
		timeout:      5 * time.Second,
		maxErrorRate: 0,
	}
	if _, err := run(context.Background(), opts, io.Discard); err == nil {
		t.Fatal("expected run to reject auth=0 credentials")
	}
}

func TestBuildTargets(t *testing.T) {
	opts := options{base: "http://example.test:8080", user: "viewer 1", pass: "p&ss", mode: "mixed"}
	targets, err := buildTargets(opts)
	if err != nil {
		t.Fatalf("buildTargets: %v", err)
	}
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(targets))
	}
	for _, target := range targets {
		if !strings.Contains(target, "username=viewer+1") || !strings.Contains(target, "password=p%26ss") {
			t.Errorf("target not URL-encoded: %s", target)
		}
	}
	if !strings.Contains(targets[0], "/player_api.php") || !strings.Contains(targets[0], "action=get_live_streams") {
		t.Errorf("unexpected player target: %s", targets[0])
	}
	if !strings.Contains(targets[1], "/get.php") || !strings.Contains(targets[1], "type=m3u_plus") {
		t.Errorf("unexpected playlist target: %s", targets[1])
	}
}
