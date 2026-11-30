package catalogserver

import (
	"context"
	"errors"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Open(ctx context.Context) (*Store, error) {
	raw := os.Getenv("CATALOG_DATABASE_URL")
	if raw == "" {
		return nil, errors.New("CATALOG_DATABASE_URL is required for the independent catalog database")
	}
	if err := Migrate(ctx, raw); err != nil {
		return nil, err
	}
	config, err := pgxpool.ParseConfig(raw)
	if err != nil {
		return nil, errors.New("invalid CATALOG_DATABASE_URL")
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, errors.New("catalog database unavailable")
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("catalog database unavailable")
	}
	return &Store{pool}, nil
}
