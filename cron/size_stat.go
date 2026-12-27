package cron

import (
	"context"

	"zgo.at/errors"
	"zgo.at/goatcounter/v2"
	"zgo.at/zdb"
)

func updateSizeStats(ctx context.Context, hits []goatcounter.Hit) error {
	err := zdb.TX(ctx, func(ctx context.Context) error {
		type key struct {
			day    string
			width  int
			pathID goatcounter.PathID
		}
		grouped := map[key]int{}
		for _, h := range hits {
			if h.Bot > 0 {
				continue
			}

			var width int
			if len(h.Size) > 0 {
				width = int(h.Size[0])
			}

			k := key{
				day:    h.CreatedAt.Format("2006-01-02"),
				width:  width,
				pathID: h.PathID,
			}
			if h.FirstVisit {
				grouped[k]++
			}
		}

		ins, err := goatcounter.Tables.SizeStats.Bulk(ctx)
		if err != nil {
			return err
		}

		siteID := goatcounter.MustGetSite(ctx).ID
		for k, count := range grouped {
			if count > 0 {
				ins.Values(siteID, k.pathID, k.day, k.width, count)
			}
		}
		return ins.Finish()
	})
	return errors.Wrap(err, "cron.updateSizeStats")
}
