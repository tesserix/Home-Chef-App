package market

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/google/uuid"
)

// Lookup resumes the same chef's daily session across devices and process restarts.
func Lookup(ctx context.Context, db *sql.DB, chef uuid.UUID, q MarketQuery) (Evidence, bool, error) {
	if !q.Public() || chef == uuid.Nil {
		return Evidence{}, false, nil
	}
	args := []any{chef, q.Dish, q.City, q.Grams}
	_, err := db.ExecContext(ctx, "INSERT INTO menu_market_jobs(chef_id,dish,city,grams) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", args...)
	if err != nil {
		return Evidence{}, false, err
	}
	var state string
	var raw []byte
	err = db.QueryRowContext(ctx, `SELECT state,quotes FROM menu_market_jobs WHERE chef_id=$1 AND dish=$2 AND city=$3 AND grams=$4 AND day=(now() AT TIME ZONE 'UTC')::date`, args...).Scan(&state, &raw)
	if err != nil {
		return Evidence{}, false, err
	}
	if state != "done" {
		return Evidence{}, state != "failed", nil
	}
	var result Evidence
	err = json.Unmarshal(raw, &result)
	return result, false, err
}

type job struct {
	ID      int64
	Chef    uuid.UUID
	Query   MarketQuery
	Attempt int
}

func claim(ctx context.Context, db *sql.DB) (job, error) {
	var j job
	err := db.QueryRowContext(ctx, `UPDATE menu_market_jobs SET state='running',attempts=attempts+1,next_at=now()+interval '30 seconds',updated_at=now()
 WHERE id=(SELECT id FROM menu_market_jobs WHERE state IN ('pending','running') AND attempts<3 AND next_at<=now() ORDER BY next_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING id,chef_id,dish,city,grams,attempts`).Scan(&j.ID, &j.Chef, &j.Query.Dish, &j.Query.City, &j.Query.Grams, &j.Attempt)
	return j, err
}

func finish(ctx context.Context, db *sql.DB, j job, quotes Evidence, success bool) error {
	state := "done"
	if !success {
		state = "pending"
		if j.Attempt >= 3 {
			state = "failed"
		}
	}
	raw, err := json.Marshal(quotes)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE menu_market_jobs SET state=$1,quotes=$2,updated_at=now(),next_at=now()+interval '1 minute'*attempts WHERE id=$3 AND attempts=$4 AND state='running'`, state, string(raw), j.ID, j.Attempt)
	return err
}

// Tick is safe on duplicate SQS wake-ups. Never hold a transaction over HTTP.
func Tick(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, "DELETE FROM menu_market_jobs WHERE created_at<now()-interval '48 hours'"); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "UPDATE menu_market_jobs SET state='failed',updated_at=now() WHERE state='running' AND attempts=3 AND next_at<=now()"); err != nil {
		return err
	}
	for range 7 {
		j, err := claim(ctx, db)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		quotes, err := SearchMarket(ctx, j.Query)
		result := Evidence{Quotes: quotes}
		if err == nil {
			result.Detail = Reference(ctx, j.Query)
		}
		if err = finish(ctx, db, j, result, err == nil); err != nil {
			return err
		}
	}
	return nil
}
