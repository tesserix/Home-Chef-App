package market

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestMarketJobs(t *testing.T) {
	dsn := os.Getenv("CHEF_TEST_DSN")
	if dsn == "" {
		t.Skip("disposable PostgreSQL required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	schema := "test_" + fmt.Sprintf("%x", uuid.New())
	exec := func(s string) {
		if _, e := db.Exec(s); e != nil {
			t.Fatal(e)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema)
	migration, err := os.ReadFile("../../migrations/20261224000001_menu_market.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(migration))
	a, b := uuid.New(), uuid.New()
	q := MarketQuery{"chicken curry", "pune", 250}
	for _, id := range []uuid.UUID{a, a, b} {
		if _, pending, err := Lookup(ctx, db, id, q); err != nil || !pending {
			t.Fatal(err, pending)
		}
	}
	first, err := claim(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	second, err := claim(ctx, db)
	if err != nil || second.Chef == first.Chef {
		t.Fatal(err)
	}
	if _, err := claim(ctx, db); err != sql.ErrNoRows {
		t.Fatal("duplicate claim", err)
	}
	exec("UPDATE menu_market_jobs SET next_at=now()-interval '1 minute' WHERE chef_id='" + first.Chef.String() + "'")
	retry, err := claim(ctx, db)
	if err != nil || retry.Attempt != 2 {
		t.Fatal(err)
	}
	if err = finish(ctx, db, retry, Evidence{Quotes: []MarketQuote{{250, "example"}}}, true); err != nil {
		t.Fatal(err)
	}
	if err = finish(ctx, db, first, Evidence{}, false); err != nil {
		t.Fatal(err)
	}
	result, pending, err := Lookup(ctx, db, first.Chef, q)
	if err != nil || pending || len(result.Quotes) != 1 {
		t.Fatal(result, pending, err)
	}
	if result, pending, err = Lookup(ctx, db, second.Chef, q); err != nil || !pending || len(result.Quotes) > 0 {
		t.Fatal("tenant leakage")
	}
}
