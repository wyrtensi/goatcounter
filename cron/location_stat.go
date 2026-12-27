package cron

import (
	"context"

	"zgo.at/errors"
	"zgo.at/goatcounter/v2"
	"zgo.at/zdb"
)

func updateLocationStats(ctx context.Context, hits []goatcounter.Hit) error {
	err := zdb.TX(ctx, func(ctx context.Context) error {
		type key struct {
			day      string
			location string
			pathID   goatcounter.PathID
		}
		grouped := map[key]int{}
		for _, h := range hits {
			if h.Bot > 0 {
				continue
			}

			k := key{
				day:      h.CreatedAt.Format("2006-01-02"),
				location: h.Location,
				pathID:   h.PathID,
			}

			// Call this for the side-effect of creating the rows in the
			// locations table. Should be the case in almost all codepaths, but
			// just to be sure. This is all cached, so there's very little
			// overhead.
			(&goatcounter.Location{}).ByCode(ctx, h.Location)

			if h.FirstVisit {
				grouped[k]++
			}
		}

		ins, err := goatcounter.Tables.LocationStats.Bulk(ctx)
		if err != nil {
			return err
		}

		siteID := goatcounter.MustGetSite(ctx).ID
		for k, count := range grouped {
			if count > 0 {
				ins.Values(siteID, k.pathID, k.day, k.location, count)
			}
		}
		return ins.Finish()
	})
	return errors.Wrap(err, "cron.updateLocationStats")
}
