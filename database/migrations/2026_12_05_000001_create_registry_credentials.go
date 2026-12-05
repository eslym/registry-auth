package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createRegistryPersonalAccessTokens(ctx context.Context) error {
	return schema.Create(ctx, "registry_personal_access_tokens", func(table *schema.Blueprint) {
		table.Text("id").Primary()
		table.Binary("secret_hash")
		table.Text("subject")
		table.Integer("expires_at")
		table.Text("scope_ceiling")
		table.Integer("revoked_at").Nullable()
	})
}

func createRegistryAccessTokens(ctx context.Context) error {
	return schema.Create(ctx, "registry_access_tokens", func(table *schema.Blueprint) {
		table.Binary("verifier").Primary()
		table.Text("subject")
		table.Text("service")
		table.Text("parent_id")
		table.Integer("expires_at")
		table.Text("scope_ceiling")
	})
}
