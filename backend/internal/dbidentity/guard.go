// Package dbidentity serializes application migrations and prevents either
// application's runner from initializing the other's database.
package dbidentity

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Lock holds a session lock across the caller's migration runner (which may
// open separate connections). The release function must always be called.
func Lock(ctx context.Context, databaseURL, application string) (func(), error) {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return nil, errors.New("migration database unavailable")
	}
	release := func() { _ = conn.Close(context.Background()) }
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock(734002,0)`); err != nil {
		release()
		return nil, errors.New("migration lock unavailable")
	}
	var organization, catalog bool
	if err = conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE c.relname IN ('schema_migrations','projects') AND n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_toast%'),
 EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE c.relname='catalog_server_schema_migrations' AND n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_toast%')`).Scan(&organization, &catalog); err != nil {
		release()
		return nil, errors.New("database identity unavailable")
	}
	if (application == "organization" && catalog) || (application == "catalog" && organization) || (application != "organization" && application != "catalog") {
		release()
		return nil, errors.New("database belongs to a different Shelfmark application")
	}
	return release, nil
}
