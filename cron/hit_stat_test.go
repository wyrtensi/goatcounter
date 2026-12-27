package cron_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/cron"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
	"zgo.at/zstd/zjson"
	"zgo.at/zstd/ztest"
	"zgo.at/zstd/ztime"
)

func TestHitStats(t *testing.T) {
	var (
		ctx  = gctest.DB(t)
		site = goatcounter.MustGetSite(ctx)
		now  = time.Date(2019, 8, 31, 14, 42, 0, 0, time.UTC)
	)

	check := func(wantT, want0 string) {
		t.Helper()

		var stats goatcounter.HitLists
		display, more, err := stats.List(ctx,
			ztime.NewRange(now.Add(-1*time.Hour)).To(now.Add(2*time.Hour)),
			goatcounter.PathFilter{}, nil, 10, goatcounter.GroupHourly)
		if err != nil {
			t.Fatal(err)
		}

		gotT := fmt.Sprintf("%d %t", display, more)
		if wantT != gotT {
			t.Fatalf("wrong totals\nhave: %s\nwant: %s", gotT, wantT)
		}
		if len(stats) != 1 {
			t.Fatalf("len(stats) is not 1: %d", len(stats))
		}

		if d := ztest.Diff(string(zjson.MustMarshal(stats[0])), want0, ztest.DiffJSON); d != "" {
			t.Error("first wrong\n" + d)
		}
	}

	// Store 3 pageviews for one session: two for "/asd" and one for "/zxc", all
	// on the same time.
	gctest.StoreHits(ctx, t, false, []goatcounter.Hit{
		{Site: site.ID, CreatedAt: now, Path: "/asd", Title: "aSd", FirstVisit: true},
		{Site: site.ID, CreatedAt: now, Path: "/asd/"}, // Trailing / should be sanitized and treated identical as /asd
		{Site: site.ID, CreatedAt: now, Path: "/zxc"},
	}...)

	check("1 false", `{
			"count": 1,
			"path_id":      1,
			"path":         "/asd",
			"event":        false,
			"title":        "aSd",
			"max":          1,
			"stats": [{
				"day":    "2019-08-31",
				"hourly": [0,0,0,0,0,0,0,0,0,0,0,0,0,0,1,0,0,0,0,0,0,0,0,0],
				"daily":  1,
				"monthly": 1,
				"weekly": 1
			}]}
		`)

	gctest.StoreHits(ctx, t, false, []goatcounter.Hit{
		{Site: site.ID, CreatedAt: now.Add(2 * time.Hour), Path: "/asd", Title: "aSd", FirstVisit: true},
		{Site: site.ID, CreatedAt: now.Add(2 * time.Hour), Path: "/asd", Title: "aSd"},
	}...)

	// Second hit is excluded because it's stored as:
	//
	// 1        1        2019-08-31 14:00:00  1
	// 1        1        2019-08-31 16:00:00  1
	//
	// And the select has:
	// hour>='2019-08-31 13:42:00' and hour<='2019-08-31 15:42:00'
	//
	// So the second is stored after the end.
	// "now" is 14:42
	// zdb.Dump(ctx, os.Stdout, `select * from hit_counts`)
	check("2 false", `{
			"count":  2,
			"path_id":       1,
			"path":          "/asd",
			"event":         false,
			"title":         "aSd",
			"max":           1,
			"stats":[{
				"day":     "2019-08-31",
				"hourly":  [0,0,0,0,0,0,0,0,0,0,0,0,0,0,1,0,1,0,0,0,0,0,0,0],
				"daily":   2,
				"monthly": 2,
				"weekly": 2
		}]}`)
}

func TestHitStatsNoCollect(t *testing.T) {
	ctx := gctest.DB(t)

	site := goatcounter.MustGetSite(ctx)
	site.Settings.Collect ^= goatcounter.CollectSession
	err := site.Update(ctx)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2019, 8, 31, 14, 42, 0, 0, time.UTC)

	gctest.StoreHits(ctx, t, false, []goatcounter.Hit{
		{Site: site.ID, CreatedAt: now, Path: "/asd", Title: "aSd"},
		{Site: site.ID, CreatedAt: now, Path: "/asd"},
		{Site: site.ID, CreatedAt: now, Path: "/zxc"},
	}...)

	check := func(wantT, want0, want1 string) {
		t.Helper()

		var stats goatcounter.HitLists
		display, more, err := stats.List(ctx,
			ztime.NewRange(now.Add(-1*time.Hour)).To(now.Add(1*time.Hour)),
			goatcounter.PathFilter{}, nil, 10, goatcounter.GroupHourly)
		if err != nil {
			t.Fatal(err)
		}

		gotT := fmt.Sprintf("%d %t", display, more)
		if wantT != gotT {
			t.Fatalf("wrong totals\nhave: %s\nwant: %s", gotT, wantT)
		}
		if len(stats) != 2 {
			t.Fatalf("len(stats) is not 2: %d", len(stats))
		}

		if d := ztest.Diff(string(zjson.MustMarshal(stats[0])), want0, ztest.DiffJSON); d != "" {
			t.Error("first wrong\n" + d)
		}

		if d := ztest.Diff(string(zjson.MustMarshal(stats[1])), want1, ztest.DiffJSON); d != "" {
			t.Error("second wrong\n" + d)
		}
	}

	check("3 false", `{
			"count":         2,
			"path_id":       1,
			"path":          "/asd",
			"event":         false,
			"title":         "aSd",
			"max":           2,
			"stats":[{
				"day":            "2019-08-31",
				"hourly":  [0,0,0,0,0,0,0,0,0,0,0,0,0,0,2,0,0,0,0,0,0,0,0,0],
				"daily":   2,
				"monthly": 2,
				"weekly": 2
		}]}`,
		`{
			"count":         1,
			"path_id":       2,
			"path":          "/zxc",
			"event":         false,
			"title":         "",
			"max":           1,
			"stats":[{
				"day":            "2019-08-31",
				"hourly":  [0,0,0,0,0,0,0,0,0,0,0,0,0,0,1,0,0,0,0,0,0,0,0,0],
				"daily":   1,
				"monthly": 1,
				"weekly": 1
		}]}`,
	)
}

func TestStatKeyCollisions(t *testing.T) {
	now := time.Date(2020, 6, 18, 12, 0, 0, 0, time.UTC)
	c1 := goatcounter.CampaignID(1)
	c12 := goatcounter.CampaignID(12)
	lang1 := "en-1"
	lang12 := "en-12"

	tests := []struct {
		table string
		setup func(ctx context.Context) error
		hits  []goatcounter.Hit
	}{
		{
			"ref_counts",
			nil,
			[]goatcounter.Hit{
				{PathID: 1, RefID: 23, CreatedAt: now, FirstVisit: true},
				{PathID: 12, RefID: 3, CreatedAt: now, FirstVisit: true},
			},
		},
		{
			"browser_stats",
			nil,
			[]goatcounter.Hit{
				{PathID: 23, BrowserID: 1, CreatedAt: now, FirstVisit: true},
				{PathID: 3, BrowserID: 12, CreatedAt: now, FirstVisit: true},
			},
		},
		{
			"system_stats",
			nil,
			[]goatcounter.Hit{
				{PathID: 23, SystemID: 1, CreatedAt: now, FirstVisit: true},
				{PathID: 3, SystemID: 12, CreatedAt: now, FirstVisit: true},
			},
		},
		{
			"size_stats",
			nil,
			[]goatcounter.Hit{
				{PathID: 23, Size: goatcounter.Floats{1}, CreatedAt: now, FirstVisit: true},
				{PathID: 3, Size: goatcounter.Floats{12}, CreatedAt: now, FirstVisit: true},
			},
		},
		{
			"campaign_stats",
			nil,
			[]goatcounter.Hit{
				{PathID: 23, CampaignID: &c1, CreatedAt: now, FirstVisit: true},
				{PathID: 3, CampaignID: &c12, CreatedAt: now, FirstVisit: true},
			},
		},
		{
			"location_stats",
			func(ctx context.Context) error {
				return zdb.Exec(ctx, `insert into locations (country, region, country_name, region_name) values ('US', '1', 'United States', ''), ('US', '12', 'United States', '')`)
			},
			[]goatcounter.Hit{
				{PathID: 23, Location: "US-1", CreatedAt: now, FirstVisit: true},
				{PathID: 3, Location: "US-12", CreatedAt: now, FirstVisit: true},
			},
		},
		{
			"language_stats",
			nil,
			[]goatcounter.Hit{
				{PathID: 23, Language: &lang1, CreatedAt: now, FirstVisit: true},
				{PathID: 3, Language: &lang12, CreatedAt: now, FirstVisit: true},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.table, func(t *testing.T) {
			ctx := gctest.DB(t)
			site := goatcounter.MustGetSite(ctx)
			if tt.setup != nil {
				if err := tt.setup(ctx); err != nil {
					t.Fatal(err)
				}
			}

			if err := cron.UpdateStats(ctx, site, site.ID, tt.hits); err != nil {
				t.Fatal(err)
			}

			var n int
			err := zdb.Get(ctx, &n, fmt.Sprintf(`select count(*) from %s`, tt.table))
			if err != nil {
				t.Fatal(err)
			}
			if n != 2 {
				t.Fatalf("expected 2 distinct rows in %s, got %d", tt.table, n)
			}
		})
	}
}
