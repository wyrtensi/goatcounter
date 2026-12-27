package db2_test

import (
	"context"
	"testing"

	"zgo.at/goatcounter/v2/pkg/db2"
	"zgo.at/zdb"
	_ "zgo.at/zdb-drivers/go-sqlite3"
)

func TestNotIn(t *testing.T) {
	db, err := zdb.Connect(context.Background(), zdb.ConnectOptions{
		Connect: "sqlite3+:memory:?cache=shared",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := zdb.WithDB(context.Background(), db)

	if zdb.SQLDialect(ctx) == zdb.DialectPostgreSQL {
		got := db2.NotIn(ctx, "path_id")
		want := zdb.SQL("not path_id = any")
		if got != want {
			t.Errorf("\nhave: %q\nwant: %q", got, want)
		}
		return
	}

	got := db2.NotIn(ctx, "path_id")
	want := zdb.SQL("path_id not in")
	if got != want {
		t.Errorf("\nhave: %q\nwant: %q", got, want)
	}

	err = zdb.Exec(ctx, `create table test_not_in (path_id integer)`)
	if err != nil {
		t.Fatal(err)
	}
	err = zdb.Exec(ctx, `insert into test_not_in (path_id) values (1), (2), (3)`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int32
	err = zdb.Select(ctx, &ids, `select path_id from test_not_in where `+string(got)+` (:paths) order by path_id`,
		map[string]any{"paths": db2.Array(ctx, []int32{2})})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != 1 || ids[1] != 3 {
		t.Errorf("unexpected ids: %v (want [1 3])", ids)
	}
}
