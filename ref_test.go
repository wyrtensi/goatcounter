package goatcounter_test

import (
	"net/url"
	"testing"
	"time"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/zjson"
	"zgo.at/zstd/ztest"
	"zgo.at/zstd/ztime"
)

func TestListRefsByPathID(t *testing.T) {
	ctx := gctest.DB(t)

	gctest.StoreHits(ctx, t, false,
		Hit{Path: "/x", Ref: "http://example.com", FirstVisit: true},
		Hit{Path: "/x", Ref: "http://example.com", FirstVisit: true},
		Hit{Path: "/x", Ref: "http://example.org", FirstVisit: true},
		Hit{Path: "/y", Ref: "http://example.org", FirstVisit: true})

	rng := ztime.NewRange(ztime.Now(ctx).Add(-1 * time.Hour)).To(ztime.Now(ctx).Add(1 * time.Hour))

	var have HitStats
	err := have.ListRefsByPathID(ctx, 1, rng, 10, 0)
	if err != nil {
		t.Fatal(err)
	}

	want := `{
		"more": false,
		"stats": [{
			"count": 2,
			"name": "example.com",
			"ref_scheme": "h"
		}, {
			"count": 1,
			"name": "example.org",
			"ref_scheme": "h"
		}]}`
	if d := ztest.Diff(zjson.MustMarshalString(have), want, ztest.DiffJSON); d != "" {
		t.Error(d)
	}
}

func TestListTopRefs(t *testing.T) {
	ctx := gctest.DB(t)

	gctest.StoreHits(ctx, t, false,
		Hit{Path: "/x", Ref: "http://example.com", FirstVisit: true},
		Hit{Path: "/x", Ref: "http://example.com"},
		Hit{Path: "/x", Ref: "http://example.org"},
		Hit{Path: "/y", Ref: "http://example.org", FirstVisit: true},
		Hit{Path: "/x", Ref: "http://example.org"})

	rng := ztime.NewRange(ztime.Now(ctx).Add(-1 * time.Hour)).To(ztime.Now(ctx).Add(1 * time.Hour))

	{
		var have HitStats
		err := have.ListTopRefs(ctx, rng, PathFilter{}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}

		want := `{
			"more": false,
			"stats": [{
				"name": "example.com",
				"count": 1,
				"ref_scheme": "h"
			}, {
				"name": "example.org",
				"count": 1,
				"ref_scheme": "h"
			}]
		}`
		if d := ztest.Diff(zjson.MustMarshalString(have), want, ztest.DiffJSON); d != "" {
			t.Error(d)
		}
	}

	{
		var have HitStats
		err := have.ListTopRefs(ctx, rng, PathFilterFromIDs([]PathID{2}), 10, 0)
		if err != nil {
			t.Fatal(err)
		}

		want := `{
			"more": false,
			"stats": [{
				"name": "example.org",
				"count": 1,
				"ref_scheme": "h"
			}]
		}`
		if d := ztest.Diff(zjson.MustMarshalString(have), want, ztest.DiffJSON); d != "" {
			t.Error(d)
		}
	}
}

func TestCleanRefURLNonHTTP(t *testing.T) {
	ctx := gctest.DB(t)
	tests := []struct {
		in   string
		want string
	}{
		{"foo?a=1", "foo"},
		{"ab?a=1", "ab"},
		{"a?a=1", "a"},
		{"https://example.com?a=1", "example.com"},
		{"/?fbclid=foo", ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			h := Hit{Ref: tt.in}
			h.RefURL, _ = url.Parse(tt.in)
			if err := h.Defaults(ctx, true); err != nil {
				t.Fatal(err)
			}
			if h.Ref != tt.want {
				t.Fatalf("got %q, want %q", h.Ref, tt.want)
			}
		})
	}
}
