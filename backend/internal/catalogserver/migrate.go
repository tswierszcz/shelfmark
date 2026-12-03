package catalogserver

import (
	"context"
	"embed"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/tswierszcz/shelfmark/backend/internal/dbidentity"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrate owns an independent ledger and never runs organization migrations.
func Migrate(ctx context.Context, databaseURL string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	release, err := dbidentity.Lock(ctx, databaseURL, "catalog")
	if err != nil {
		return err
	}
	defer release()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return errors.New("catalog database unavailable")
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS catalog_server_schema_migrations(version integer PRIMARY KEY)`); err != nil {
		return err
	}
	var applied bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM catalog_server_schema_migrations WHERE version=1)`).Scan(&applied); err != nil {
		return err
	}
	if !applied {
		sql, _ := migrations.ReadFile("migrations/0001_catalog_server.up.sql")
		if _, err = tx.Exec(ctx, string(sql)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO catalog_server_schema_migrations VALUES(1)`); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
