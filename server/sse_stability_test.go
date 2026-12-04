package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSSESurvivesServerReadTimeoutAndEvictsStaleSubscribers(t *testing.T) {
	prevInterval := sseHeartbeatInterval
	sseHeartbeatInterval = 50 * time.Millisecond
	t.Cleanup(func() { sseHeartbeatInterval = prevInterval })

	a, _, _, bob, _ := testApp(t)
	srv := httptest.NewUnstartedServer(a.Handler())
	// Match production http.Server timeouts (shortened so ReadTimeout would fire during this test if not cleared).
	srv.Config.ReadHeaderTimeout = 10 * time.Second
	srv.Config.ReadTimeout = 80 * time.Millisecond
	srv.Config.IdleTimeout = 75 * time.Second
	srv.Start()
	defer srv.Close()
	a.cfg.Listen = srv.Listener.Addr().String()

	bt := loginTest(t, srv, bob.Username)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+bt)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("expected 200 SSE, got %d", res.StatusCode)
	}
	sc := bufio.NewScanner(res.Body)
	gotRetry := false
	gotReady := false
	heartbeats := 0
	for sc.Scan() {
		line := sc.Text()
		if line == "retry: 2000" {
			gotRetry = true
		}
		if line == "event: ready" {
			gotReady = true
		}
		if line == "event: heartbeat" {
			heartbeats++
			if heartbeats >= 3 {
				break
			}
		}
	}
	if !gotRetry || !gotReady || heartbeats < 3 {
		t.Fatalf("SSE ended early (err=%v): retry=%v ready=%v heartbeats=%d", sc.Err(), gotRetry, gotReady, heartbeats)
	}
	cancel()

	// Verify Hub evicts oldest stale subscriber on 13th subscription instead of failing with 429.
	var firstCh chan string
	unsubs := make([]func() bool, 0, 13)
	for i := 0; i < 13; i++ {
		ch, unsub, _, ok := a.hub.subscribeWithPresence("evict-user")
		if !ok {
			t.Fatalf("subscribe %d unexpectedly rejected", i)
		}
		if i == 0 {
			firstCh = ch
		}
		unsubs = append(unsubs, unsub)
	}
	select {
	case _, open := <-firstCh:
		if open {
			t.Fatal("expected oldest channel to be closed on eviction")
		}
	default:
		t.Fatal("oldest channel was not evicted")
	}
	if !a.hub.isOnline("evict-user") {
		t.Fatal("user should remain online after eviction")
	}
	for _, unsub := range unsubs {
		unsub()
	}
	if a.hub.isOnline("evict-user") {
		t.Fatal("user should be offline after all unsubscribes")
	}
	if !strings.Contains(srv.URL, "127.0.0.1") {
		t.Fatalf("unexpected test URL %s", srv.URL)
	}
}
