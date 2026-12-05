package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOpaqueLoginRequests(ctx context.Context) error {
	return schema.Create(ctx, "opaque_login_requests", func(table *schema.Blueprint) {
		table.Text("verifier").Primary()
		table.Text("binding").Unique()
		table.ForeignID("user_id").Nullable().Constrained()
		table.Text("expected_mac")
		table.Integer("expires_at")
	})
}
