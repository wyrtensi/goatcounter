package cron

import (
	"context"

	"zgo.at/errors"
	"zgo.at/goatcounter/v2"
	"zgo.at/zdb"
)

func updateSystemStats(ctx context.Context, hits []goatcounter.Hit) error {
	err := zdb.TX(ctx, func(ctx context.Context) error {
		type key struct {
			day      string
			systemID goatcounter.SystemID
			pathID   goatcounter.PathID
		}
		grouped := map[key]int{}
		for _, h := range hits {
			if h.Bot > 0 {
				continue
			}
			if h.SystemID == 0 {
				continue
			}

			k := key{
				day:      h.CreatedAt.Format("2006-01-02"),
				systemID: h.SystemID,
				pathID:   h.PathID,
			}
			if h.FirstVisit {
				grouped[k]++
			}
		}

		ins, err := goatcounter.Tables.SystemStats.Bulk(ctx)
		if err != nil {
			return err
		}

		siteID := goatcounter.MustGetSite(ctx).ID
		for k, count := range grouped {
			if count > 0 {
				ins.Values(siteID, k.pathID, k.day, k.systemID, count)
			}
		}
		return ins.Finish()
	})
	return errors.Wrap(err, "cron.updateSystemStats")
}
