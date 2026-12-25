package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDailyUsagesTable(ctx context.Context) error {
	return schema.Create(ctx, "daily_usages", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("usage_date")
		table.Integer("requests_used").Default(0)
		table.Integer("characters_used").Default(0)
		table.Timestamps()

		table.Unique("user_id", "usage_date")
	})
}
