package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/services"
)

type BootstrapAdministrator struct {
	email string
	name  string
}

func (*BootstrapAdministrator) Name() string { return "admin:bootstrap" }
func (*BootstrapAdministrator) Description() string {
	return "Create the first administrator's one-time enrollment invitation"
}
func (b *BootstrapAdministrator) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.email, "email", "", "Administrator email address")
	flags.StringVar(&b.name, "name", "Administrator", "Administrator display name")
}
func (b *BootstrapAdministrator) Run(ctx context.Context, c *console.Console) error {
	s := services.From(ctx)
	invitation, err := actions.BootstrapAdministrator(ctx, s.RegistryConfig.ExternalURL, b.name, b.email, s.InvitationLifetime)
	if err != nil {
		return err
	}
	c.Warn("Keep this one-time invitation private. The recipient chooses their password in the browser.")
	c.Line(invitation)
	return nil
}
