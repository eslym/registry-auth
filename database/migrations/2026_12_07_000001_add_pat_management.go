package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addPATManagement(ctx context.Context) error {
	return schema.Alter(ctx, "registry_personal_access_tokens", func(table *schema.Blueprint) {
		table.ForeignID("user_id").Nullable().Constrained().CascadeOnDelete()
		table.String("name").Default("")
		table.String("mode").Default("inherit")
		table.Text("restriction_rules").Default("[]")
	})
}
