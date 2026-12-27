package handlers

import (
	"strings"
	"testing"
	"time"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zcache/v2"
)

func TestVCounterCacheExpirationAndRefresh(t *testing.T) {
	origCache := vcounterCache
	origUpdate := vcounterUpdate
	t.Cleanup(func() {
		vcounterCache = origCache
		vcounterUpdate = origUpdate
	})

	ctx := gctest.DB(t)
	site := Site(ctx)
	site.Settings.AllowCounter = true
	if err := site.Update(ctx); err != nil {
		t.Fatal(err)
	}

	router := newBackend(ctx)

	doReq := func(path string) (int, string, string) {
		t.Helper()
		r, rr := newTest(ctx, "GET", path, nil)
		router.ServeHTTP(rr, r)
		return rr.Code, rr.Body.String(), rr.Header().Get("Expires")
	}

	// 1. Cached responses must keep the entry's original Expires header
	// rather than sliding Expires forward on every request.
	vcounterCache = zcache.New[string, vcache](5*time.Second, time.Hour)
	vcounterUpdate = zcache.New[string, struct{}](zcache.NoExpiration, zcache.NoExpiration)

	code, body, exp1 := doReq("/counter/%2Fnew-page.json")
	if code != 404 {
		t.Fatalf("first request: got status %d (%s), want 404", code, body)
	}
	expTime, err := time.Parse(time.RFC1123Z, exp1)
	if err != nil {
		t.Fatalf("parse Expires %q: %v", exp1, err)
	}
	if rem := time.Until(expTime); rem <= 0 || rem > vcounterNotFoundTTL+5*time.Second {
		t.Errorf("404 Expires remaining = %v, want <= %v", rem, vcounterNotFoundTTL)
	}
	time.Sleep(1100 * time.Millisecond) // RFC1123Z has 1-second resolution
	code, _, exp2 := doReq("/counter/%2Fnew-page.json")
	if code != 404 {
		t.Fatalf("cached request: got status %d, want 404", code)
	}
	if exp1 != exp2 {
		t.Errorf("Expires drifted on cached response: first=%q second=%q", exp1, exp2)
	}

	// 2. Record a visit for /new-page, expire the cache entry, and verify the
	// stale-while-revalidate background refresh succeeds even after the
	// triggering request's middleware context is canceled.
	gctest.StoreHits(ctx, t, false, goatcounter.Hit{
		Path:       "/new-page",
		FirstVisit: true,
	})

	vcounterCache = zcache.New[string, vcache](30*time.Millisecond, time.Hour)
	vcounterUpdate = zcache.New[string, struct{}](zcache.NoExpiration, zcache.NoExpiration)
	vcounterCache.Set("1-/new-page.json--", vcache{
		out:      []byte(`{"count_unique":"0", "count":"0"}`),
		ct:       "application/json",
		notfound: true,
		created:  time.Now().Add(-time.Hour),
	})
	time.Sleep(50 * time.Millisecond)

	// Trigger stale serve + background refresh.
	code, _, _ = doReq("/counter/%2Fnew-page.json")
	if code != 404 {
		t.Fatalf("stale trigger request: got status %d, want 404", code)
	}

	// Wait briefly for the background goroutine to finish updating the cache.
	deadline := time.Now().Add(2 * time.Second)
	for {
		code, body, _ = doReq("/counter/%2Fnew-page.json")
		if code == 200 && strings.Contains(body, `"1"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background refresh never updated cache: last status=%d body=%s", code, body)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestVCounterStyleNoBrandingAndEndDate(t *testing.T) {
	origCache := vcounterCache
	origUpdate := vcounterUpdate
	t.Cleanup(func() {
		vcounterCache = origCache
		vcounterUpdate = origUpdate
	})
	vcounterCache = zcache.New[string, vcache](time.Minute, time.Minute)
	vcounterUpdate = zcache.New[string, struct{}](zcache.NoExpiration, zcache.NoExpiration)

	ctx := gctest.DB(t)
	site := Site(ctx)
	site.Settings.AllowCounter = true
	if err := site.Update(ctx); err != nil {
		t.Fatal(err)
	}

	gctest.StoreHits(ctx, t, false, goatcounter.Hit{
		Path:       "/styled",
		FirstVisit: true,
		CreatedAt:  time.Date(2025, 6, 15, 14, 0, 0, 0, time.UTC),
	})

	router := newBackend(ctx)
	doReq := func(path string) (int, string) {
		t.Helper()
		r, rr := newTest(ctx, "GET", path, nil)
		router.ServeHTTP(rr, r)
		return rr.Code, rr.Body.String()
	}

	// Reject '<' and '>' in style to prevent HTML/SVG tag breakout.
	for _, q := range []string{
		"/counter/%2Fstyled.html?style=%3C/style%3E%3Cscript%3Ealert(1)%3C/script%3E",
		"/counter/%2Fstyled.svg?style=%3C/style%3E%3Cscript%3Ealert(1)%3C/script%3E",
		"/counter/%2Fstyled.html?style=div%3Espan",
	} {
		code, body := doReq(q)
		if code != 400 {
			t.Errorf("%s: got status %d (%s), want 400", q, code, body)
		}
	}

	// Custom style must not poison the shared cache or store an entry per style.
	code, body := doReq("/counter/%2Fstyled.html?style=body%7Bcolor:red%7D")
	if code != 200 || !strings.Contains(body, "body{color:red}") {
		t.Fatalf("custom style request: status=%d body=%s", code, body)
	}
	code, body = doReq("/counter/%2Fstyled.html")
	if code != 200 || strings.Contains(body, "body{color:red}") {
		t.Fatalf("default request poisoned by custom style: status=%d body=%s", code, body)
	}

	// no_branding must not collide with the branded cache entry.
	if !strings.Contains(body, "stats by GoatCounter") {
		t.Fatalf("expected branding in default HTML response")
	}
	code, nbBody := doReq("/counter/%2Fstyled.html?no_branding=1")
	if code != 200 || strings.Contains(nbBody, "stats by GoatCounter") {
		t.Fatalf("no_branding HTML response collided with branded cache: status=%d", code)
	}

	code, svgBody := doReq("/counter/%2Fstyled.svg")
	if code != 200 || !strings.Contains(svgBody, "stats by GoatCounter") {
		t.Fatalf("expected branding in default SVG response: status=%d", code)
	}
	code, svgNBBody := doReq("/counter/%2Fstyled.svg?no_branding=1")
	if code != 200 || strings.Contains(svgNBBody, "stats by GoatCounter") {
		t.Fatalf("no_branding SVG response collided with branded cache: status=%d", code)
	}

	// end=YYYY-MM-DD must include hits recorded later that day.
	code, endBody := doReq("/counter/%2Fstyled.json?start=2025-06-15&end=2025-06-15")
	if code != 200 || !strings.Contains(endBody, `"1"`) {
		t.Fatalf("end=YYYY-MM-DD missed hit during end day: status=%d body=%s", code, endBody)
	}
}
