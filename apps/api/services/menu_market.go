package services

import (
	"context"
	"log"
	"os"

	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/internal/market"
)

func MenuMarket(ctx context.Context, chef uuid.UUID, q market.MarketQuery) (market.Evidence, bool) {
	if os.Getenv("FE3DR_MARKET_SEARCH") != "true" || !q.Public() {
		return market.Evidence{}, false
	}
	db, err := database.DB.DB()
	if err != nil {
		return market.Evidence{}, false
	}
	result, pending, err := market.Lookup(ctx, db, chef, q)
	if err != nil {
		log.Print("menu market lookup unavailable")
		return market.Evidence{}, false
	}
	return result, pending
}
