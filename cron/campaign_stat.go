package cron

import (
	"context"

	"zgo.at/errors"
	"zgo.at/goatcounter/v2"
	"zgo.at/zdb"
)

func updateCampaignStats(ctx context.Context, hits []goatcounter.Hit) error {
	err := zdb.TX(ctx, func(ctx context.Context) error {
		type key struct {
			day        string
			campaignID goatcounter.CampaignID
			ref        string
			pathID     goatcounter.PathID
		}
		grouped := map[key]int{}
		for _, h := range hits {
			if h.Bot > 0 || h.CampaignID == nil || *h.CampaignID == 0 {
				continue
			}

			k := key{
				day:        h.CreatedAt.Format("2006-01-02"),
				campaignID: *h.CampaignID,
				ref:        h.Ref,
				pathID:     h.PathID,
			}
			if h.FirstVisit {
				grouped[k]++
			}
		}

		ins, err := goatcounter.Tables.CampaignStats.Bulk(ctx)
		if err != nil {
			return err
		}

		siteID := goatcounter.MustGetSite(ctx).ID
		for k, count := range grouped {
			if count > 0 {
				ins.Values(siteID, k.pathID, k.day, k.campaignID, k.ref, count)
			}
		}
		return ins.Finish()
	})
	return errors.Wrap(err, "cron.updateCampaignStats")
}
