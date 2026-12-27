package cron

import (
	"context"

	"zgo.at/errors"
	"zgo.at/goatcounter/v2"
	"zgo.at/zdb"
)

func updateRefCounts(ctx context.Context, hits []goatcounter.Hit) error {
	err := zdb.TX(ctx, func(ctx context.Context) error {
		// Group by hour + pathID + ref.
		type key struct {
			hour   string
			pathID goatcounter.PathID
			refID  goatcounter.RefID
		}
		grouped := map[key]int{}
		for _, h := range hits {
			if h.Bot > 0 {
				continue
			}

			k := key{
				hour:   h.CreatedAt.Format("2006-01-02 15:00:00"),
				pathID: h.PathID,
				refID:  h.RefID,
			}
			if h.FirstVisit {
				grouped[k]++
			}
		}

		ins, err := goatcounter.Tables.RefCounts.Bulk(ctx)
		if err != nil {
			return err
		}

		siteID := goatcounter.MustGetSite(ctx).ID
		for k, total := range grouped {
			if total > 0 {
				ins.Values(siteID, k.pathID, k.hour, k.refID, total)
			}
		}
		return ins.Finish()
	})
	return errors.Wrap(err, "cron.updateRefCounts")
}
