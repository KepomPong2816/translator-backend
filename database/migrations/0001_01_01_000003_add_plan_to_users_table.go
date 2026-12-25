package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addPlanToUsersTable(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("plan").Default("free")
		table.Timestamp("plan_expires_at").Nullable()
	})
}
