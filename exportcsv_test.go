package goatcounter_test

import (
	"compress/gzip"
	"os"
	"strings"
	"testing"
	"time"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
	"zgo.at/zstd/zjson"
	"zgo.at/zstd/ztest"
)

func TestCSVExport(t *testing.T) {
	ctx := gctest.DB(t)

	var site goatcounter.Site
	site.Defaults(ctx)
	site.Code = "gctest2"
	site.Settings.Collect.Set(goatcounter.CollectHits)
	ctx = gctest.Site(ctx, t, &site, nil)
	ctx = goatcounter.WithSite(ctx, &site)

	dump := func() string {
		return zdb.DumpString(ctx, `
		select
			hits.site_id,

			paths.path,
			paths.title,
			paths.event,

			browsers.name || ' ' || browsers.version as browser,
			systems.name  || ' ' || systems.version  as system,

			-- hits.session,
			hits.ref,
			hits.ref_scheme as ref_s,
			hits.size,
			hits.location as loc,
			hits.first_visit as first,
			hits.created_at
		from hits
		join paths       using (path_id)
		join browsers    using (browser_id)
		join systems     using (system_id)
		order by hit_id asc`)
	}

	d1 := time.Date(2019, 6, 18, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2019, 6, 19, 0, 0, 0, 0, time.UTC)
	gctest.StoreHits(ctx, t, false, []goatcounter.Hit{
		{Path: "/asd", CreatedAt: d1, UserAgentHeader: "Mozilla/5.0 (X11; Linux x86_64; rv:80.0) Gecko/20100101 Firefox/80.0", Title: "Page asd"},
		{Path: "/zxc", CreatedAt: d1, UserAgentHeader: "Mozilla/5.0 (X11; Linux x86_64; rv:80.0) Gecko/20100101 Firefox/80.0", Title: "Page zxc"},
		{Path: "event", CreatedAt: d2, Event: true},
		{Path: "bot-event", CreatedAt: d2, Event: true, Bot: 1},
		{
			Path:            "/asd",
			CreatedAt:       d2,
			UserAgentHeader: "Mozilla/5.0 (X11; Linux x86_64; rv:79.0) Gecko/20100101 Firefox/79.0",
			Title:           "Other",
			Location:        "ID",
			Size:            goatcounter.Floats{1024, 768, 1},
			Ref:             "https://example.com/p",
		},
	}...)

	initial := dump()

	var export goatcounter.Export
	defer func() {
		if export.Path != "" {
			os.Remove(export.Path)
		}
	}()
	t.Run("export", func(t *testing.T) {
		fp, err := export.CreateCSV(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer fp.Close()

		export.RunCSV(ctx, fp, false)

		want := strings.ReplaceAll(`{
			"id": 1,
			"site_id": 2,
			"format": "csv",
			"last_hit_id": 4,
			"path": "%(ANY)goatcounter-export-gctest2-%(YEAR)%(MONTH)%(DAY)T%(ANY)Z-0.csv.gz",
			"created_at": "%(YEAR)-%(MONTH)-%(DAY)T%(ANY)Z",
			"finished_at": "%(YEAR)-%(MONTH)-%(DAY)T%(ANY)Z",
			"num_rows": 4,
			"size": "0.1",
			"hash": "sha256-d394de63fa77336cd1ef7f2190c4d7aa1f82b94cabe234b343b08b27b56e4486",
			"error": null
		}`, "\t", "")
		got := string(zjson.MustMarshalIndent(export, "", ""))
		if d := ztest.DiffMatch(got, want); d != "" {
			t.Fatal(d)
		}

		var exports goatcounter.Exports
		err = exports.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(exports) != 1 {
			t.Fatal("exports.List()")
		}
	})

	t.Run("import", func(t *testing.T) {
		fp, err := os.Open(export.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer fp.Close()

		gzfp, err := gzip.NewReader(fp)
		if err != nil {
			t.Fatal(err)
		}
		defer gzfp.Close()

		goatcounter.ImportCSV(ctx, gzfp, true, false, func(hit goatcounter.Hit, final bool) {
			if !final {
				goatcounter.Memstore.Append(hit)
			}
		})

		_, err = goatcounter.Memstore.Persist(ctx)
		if err != nil {
			t.Fatal(err)
		}

		out := dump()
		if d := ztest.Diff(out, initial); d != "" {
			t.Error(d)
		}
	})
}

func TestImportCSVEmptyHeader(t *testing.T) {
	ctx := gctest.DB(t)
	persist := func(goatcounter.Hit, bool) {}

	for _, input := range []string{"", "\n", "\"\"\n", "1Path\n"} {
		_, err := goatcounter.ImportCSV(ctx, strings.NewReader(input), false, false, persist)
		if err == nil {
			t.Errorf("input %q: expected error, got nil", input)
		}
	}
}

func TestExportCSVRowHitValidationAndUTC(t *testing.T) {
	ctx := gctest.DB(t)
	siteID := goatcounter.MustGetSite(ctx).ID

	t.Run("validation errors not bypassed when size is set", func(t *testing.T) {
		cases := []struct {
			name string
			row  goatcounter.ExportCSVRow
		}{
			{
				name: "missing path",
				row: goatcounter.ExportCSVRow{
					Path:       "",
					Event:      "0",
					Bot:        "0",
					FirstVisit: "1",
					Size:       "1024,0,1",
					CreatedAt:  "2020-06-18T12:00:00Z",
				},
			},
			{
				name: "invalid date",
				row: goatcounter.ExportCSVRow{
					Path:       "/ok",
					Event:      "0",
					Bot:        "0",
					FirstVisit: "1",
					Size:       "1024,0,1",
					CreatedAt:  "not-a-date",
				},
			},
			{
				name: "invalid ref scheme",
				row: goatcounter.ExportCSVRow{
					Path:       "/ok",
					Event:      "0",
					Bot:        "0",
					FirstVisit: "1",
					RefScheme:  "z",
					Size:       "1024,0,1",
					CreatedAt:  "2020-06-18T12:00:00Z",
				},
			},
			{
				name: "invalid size",
				row: goatcounter.ExportCSVRow{
					Path:       "/ok",
					Event:      "0",
					Bot:        "0",
					FirstVisit: "1",
					Size:       "not-a-size",
					CreatedAt:  "2020-06-18T12:00:00Z",
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := tc.row.Hit(ctx, siteID); err == nil {
					t.Errorf("expected validation error, got nil")
				}
			})
		}
	})

	t.Run("created_at normalized to UTC", func(t *testing.T) {
		row := goatcounter.ExportCSVRow{
			Path:       "/tz",
			Event:      "0",
			Bot:        "0",
			FirstVisit: "1",
			Size:       "1024,0,1",
			CreatedAt:  "2020-06-18T14:30:00+02:00",
		}
		hit, err := row.Hit(ctx, siteID)
		if err != nil {
			t.Fatal(err)
		}
		want := time.Date(2020, 6, 18, 12, 30, 0, 0, time.UTC)
		if hit.CreatedAt.Location() != time.UTC || !hit.CreatedAt.Equal(want) {
			t.Fatalf("CreatedAt: have %v (%v), want %v (UTC)", hit.CreatedAt, hit.CreatedAt.Location(), want)
		}
	})
}
