package migrations

import (
	"context"
	"go.laravel.com/db"
)

func createRegistryPersonalAccessTokens(ctx context.Context) error {
	_, err := db.Exec(ctx, `CREATE TABLE registry_personal_access_tokens (
		id TEXT PRIMARY KEY, secret_hash BLOB NOT NULL, subject TEXT NOT NULL,
		expires_at INTEGER NOT NULL, scope_ceiling TEXT NOT NULL, revoked_at INTEGER
	)`)
	return err
}

func createRegistryAccessTokens(ctx context.Context) error {
	_, err := db.Exec(ctx, `CREATE TABLE registry_access_tokens (
		verifier BLOB PRIMARY KEY, subject TEXT NOT NULL, service TEXT NOT NULL,
		parent_id TEXT NOT NULL, expires_at INTEGER NOT NULL, scope_ceiling TEXT NOT NULL
	)`)
	return err
}
