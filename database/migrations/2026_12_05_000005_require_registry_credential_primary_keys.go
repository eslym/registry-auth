package migrations

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func requireRegistryCredentialPrimaryKeys(ctx context.Context) error {
	for _, check := range []struct {
		table  string
		column string
	}{
		{table: "registry_personal_access_tokens", column: "id"},
		{table: "registry_access_tokens", column: "verifier"},
	} {
		count, err := db.SelectOne[int64](ctx, "SELECT COUNT(*) FROM "+check.table+" WHERE "+check.column+" IS NULL")
		if err != nil {
			return err
		}
		if count != 0 {
			return errors.New("cannot require non-null " + check.table + "." + check.column + ": existing rows have no primary key")
		}
	}

	if err := schema.Alter(ctx, "registry_personal_access_tokens", func(table *schema.Blueprint) {
		table.Text("id").Primary().Change()
	}); err != nil {
		return err
	}
	return schema.Alter(ctx, "registry_access_tokens", func(table *schema.Blueprint) {
		table.Binary("verifier").Primary().Change()
	})
}
