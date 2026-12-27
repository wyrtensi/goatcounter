package goatcounter_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
	"zgo.at/zstd/ztime"
	"zgo.at/zvalidate"
)

func TestGetAccount(t *testing.T) {
	ctx := gctest.DB(t)

	a := MustGetAccount(ctx)
	if a.ID != MustGetSite(ctx).ID {
		t.Fatal()
	}

	ctx2 := gctest.Site(ctx, t, &Site{Parent: &MustGetSite(ctx).ID}, nil)
	a2 := MustGetAccount(ctx2)
	if a2.ID != MustGetSite(ctx).ID {
		t.Fatal()
	}

	if MustGetSite(ctx).ID != 1 || MustGetSite(ctx2).ID != 2 {
		t.Fatal() // Make sure original isn't modified.
	}
}

func TestSiteInsert(t *testing.T) {
	ctx := gctest.DB(t)

	s := Site{Code: "the-code"}
	err := s.Insert(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if s.ID == 0 {
		t.Fatal("ID is 0")
	}
}

func TestSiteValidate(t *testing.T) {
	tests := []struct {
		in    Site
		prefn func(context.Context)
		want  map[string][]string
	}{
		{
			Site{Code: "hello-0", State: StateActive},
			nil,
			nil,
		},
		{
			Site{Code: "h€llo", State: StateActive},
			nil,
			map[string][]string{"code": {"must be a valid hostname: invalid character: '€'"}},
		},
		{
			Site{Code: "hel_lo", State: StateActive},
			nil,
			map[string][]string{"code": {"cannot contain '_'"}},
		},
		{
			Site{Code: "hello", State: StateActive},
			func(ctx context.Context) {
				s := Site{Code: "hello", State: StateActive}
				err := s.Insert(ctx)
				if err != nil {
					panic(err)
				}
			},
			map[string][]string{"code": {"already exists"}},
		},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			ctx := gctest.DB(t)

			if tt.prefn != nil {
				tt.prefn(ctx)
			}

			tt.in.Defaults(ctx)
			err := tt.in.Validate(ctx)
			if err == nil && tt.want == nil {
				return
			}

			verr, ok := err.(*zvalidate.Validator)
			if !ok {
				t.Fatalf("unexpected error type %T: %#[1]v", err)
			}

			if !reflect.DeepEqual(verr.Errors, tt.want) {
				t.Errorf("wrong error\nout:  %s\nwant: %s", verr.Errors, tt.want)
			}
		})
	}
}

func TestSitesOldSoftDeleted(t *testing.T) {
	ctx := gctest.DB(t)

	recent := Site{Code: "recent-del"}
	if err := recent.Insert(ctx); err != nil {
		t.Fatal(err)
	}
	if err := recent.Delete(ctx, true); err != nil {
		t.Fatal(err)
	}

	old := Site{Code: "old-del"}
	if err := old.Insert(ctx); err != nil {
		t.Fatal(err)
	}
	oldID := old.ID
	if err := old.Delete(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := zdb.Exec(ctx, `update sites set updated_at=$1 where site_id=$2`,
		ztime.Now(ctx).Add(-8*24*time.Hour), oldID); err != nil {
		t.Fatal(err)
	}

	var got Sites
	if err := got.OldSoftDeleted(ctx); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != oldID {
		t.Fatalf("expected only old site %d, got %+v", oldID, got)
	}
}
