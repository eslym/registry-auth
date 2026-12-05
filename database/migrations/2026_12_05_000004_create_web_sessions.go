package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createWebSessions(ctx context.Context) error {
	if err := schema.Create(ctx, "web_sessions", func(table *schema.Blueprint) {
		table.Text("verifier").Primary()
		table.ForeignID("user_id").Constrained()
		table.Integer("created_at")
		table.Integer("last_seen_at")
	}); err != nil {
		return err
	}
	return schema.Create(ctx, "opaque_login_requests", func(table *schema.Blueprint) {
		table.Text("verifier").Primary()
		table.Text("binding").Unique()
		table.ForeignID("user_id").Nullable().Constrained()
		table.Text("expected_mac")
		table.Integer("expires_at")
	})
}
