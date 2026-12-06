package portmap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestRequestCannotReviveExpiredRouteBeforeSweep(t *testing.T) {
	m, p, advance := testManager(t)
	_, err := m.Ensure(context.Background(), "p.example.com", 8421)
	if err != nil {
		t.Fatal(err)
	}
	advance(10 * time.Minute)
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("GET", "https://p.example.com/", nil))
	if rec.Code != http.StatusServiceUnavailable || len(m.List()) != 1 {
		t.Fatalf("late request revived or dropped history: %d %v", rec.Code, m.List())
	}
	if _, err := m.Ensure(context.Background(), "p.example.com", 8421); err != nil {
		t.Fatal(err)
	}
	if len(p.published) != 2 || len(m.List()) != 1 {
		t.Fatal("explicit ensure should reactivate expired route")
	}
}
func TestStopCancelsInFlightRequests(t *testing.T) {
	entered := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done() }))
	defer origin.Close()
	u, _ := url.Parse(origin.URL)
	port, _ := strconv.Atoi(u.Port())
	m, _, _ := testManager(t)
	_, _ = m.Ensure(context.Background(), "p.example.com", port)
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "https://p.example.com/stream", nil))
	}()
	<-entered
	if err := m.Stop(context.Background(), "p.example.com"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("stopped request still forwarding")
	}
	if routes := m.List(); len(routes) != 1 || routes[0].Status != StatusDown {
		t.Fatalf("stopped mapping was removed: %v", routes)
	}
}

func TestEnsureAtResumesRemainingIdleWindow(t *testing.T) {
	m, p, advance := testManager(t)
	ctx := context.Background()
	now := m.now()
	// The last real request was nine minutes before this process started, so a
	// restored route has one minute left rather than a fresh ten.
	route, err := m.EnsureAt(ctx, "p.example.com", 8421, now.Add(-9*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	want := now.Add(time.Minute)
	if route.ExpiresAt == nil || !route.ExpiresAt.Equal(want) {
		t.Fatalf("expiresAt=%v want %v", route.ExpiresAt, want)
	}
	if got := m.List(); len(got) != 1 || got[0].ExpiresAt == nil || !got[0].ExpiresAt.Equal(want) {
		t.Fatalf("list=%v", got)
	}
	advance(time.Minute)
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := m.List(); len(got) != 1 || got[0].Status != StatusDown || len(p.removed) != 1 {
		t.Fatalf("restored route outlived its lease: %v removed=%v", got, p.removed)
	}
}

func TestEnsureAtZeroSeedMatchesEnsureAndClampsFuture(t *testing.T) {
	m, _, _ := testManager(t)
	ctx := context.Background()
	now := m.now()
	route, err := m.EnsureAt(ctx, "zero.example.com", 8421, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if route.ExpiresAt == nil || !route.ExpiresAt.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("zero seed expiresAt=%v", route.ExpiresAt)
	}
	route, err = m.EnsureAt(ctx, "future.example.com", 8422, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if route.ExpiresAt == nil || !route.ExpiresAt.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("future seed expiresAt=%v", route.ExpiresAt)
	}
}
