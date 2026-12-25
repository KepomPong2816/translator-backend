package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addExpiresAtToPersonalAccessTokensTable(ctx context.Context) error {
	return schema.Alter(ctx, "personal_access_tokens", func(table *schema.Blueprint) {
		table.Timestamp("expires_at").Nullable()
	})
}
