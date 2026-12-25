package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createLicenseKeysTable(ctx context.Context) error {
	return schema.Create(ctx, "license_keys", func(table *schema.Blueprint) {
		table.ID()
		table.String("code").Unique()
		table.String("plan").Default("pro")
		table.Integer("duration_days").Default(30)
		table.BigInteger("redeemed_by_user_id").Nullable()
		table.Timestamp("redeemed_at").Nullable()
		table.String("note").Nullable()
		table.Timestamps()

		table.Index("redeemed_by_user_id")
	})
}
