package commands

import (
	"context"
	"flag"
	"fmt"

	"go.laravel.com/console"

	"app/services"
)

// LicenseGenerate creates one or more redeemable license keys.
type LicenseGenerate struct {
	plan  string
	days  int
	count int
	note  string
}

func (*LicenseGenerate) Name() string { return "license:generate" }
func (*LicenseGenerate) Description() string {
	return "Generate redeemable license keys for upgrading users"
}

func (cmd *LicenseGenerate) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.plan, "plan", "pro", "Plan granted by the key (pro or free)")
	flags.IntVar(&cmd.days, "days", 30, "Duration in days (0 for lifetime)")
	flags.IntVar(&cmd.count, "count", 1, "Number of license keys to generate")
	flags.StringVar(&cmd.note, "note", "", "Optional note (e.g. order ID or buyer name)")
}

func (cmd *LicenseGenerate) Run(ctx context.Context, c *console.Console) error {
	if cmd.count < 1 || cmd.count > 100 {
		return fmt.Errorf("count must be between 1 and 100")
	}

	svc := services.From(ctx).Licensing
	for i := 0; i < cmd.count; i++ {
		key, err := svc.GenerateKey(ctx, cmd.plan, cmd.days, cmd.note)
		if err != nil {
			return err
		}
		c.Line(key.Code)
	}

	c.Successf("Generated %d %s license key(s) (%d days).", cmd.count, cmd.plan, cmd.days)
	return nil
}
