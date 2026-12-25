package migrations

import (
	"go.laravel.com/cache"
	"go.laravel.com/db"
)

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: cache.CreateTables},
	{Name: "0001_01_01_000002_create_personal_access_tokens_table", Run: createPersonalAccessTokensTable},
	{Name: "0001_01_01_000003_add_plan_to_users_table", Run: addPlanToUsersTable},
	{Name: "0001_01_01_000004_add_expires_at_to_personal_access_tokens_table", Run: addExpiresAtToPersonalAccessTokensTable},
	{Name: "0001_01_01_000005_create_license_keys_table", Run: createLicenseKeysTable},
	{Name: "0001_01_01_000006_create_daily_usages_table", Run: createDailyUsagesTable},
}
