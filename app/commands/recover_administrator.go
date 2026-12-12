package commands

import (
	"context"
	"errors"
	"flag"
	"strings"

	"go.laravel.com/console"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/services"
)

type RecoverAdministrator struct {
	email string
}

func (*RecoverAdministrator) Name() string { return "admin:recover" }
func (*RecoverAdministrator) Description() string {
	return "Issue a local break-glass OPAQUE recovery invitation to an administrator"
}
func (r *RecoverAdministrator) Flags(flags *flag.FlagSet) {
	flags.StringVar(&r.email, "email", "", "Email address of the administrator to recover")
}
func (r *RecoverAdministrator) Run(ctx context.Context, c *console.Console) error {
	if strings.TrimSpace(r.email) == "" {
		return errors.New("provide the administrator's email address with --email")
	}
	s := services.From(ctx)
	invitation, err := actions.RecoverAdministrator(ctx, strings.ToLower(strings.TrimSpace(r.email)), s.RegistryConfig.ExternalURL, s.InvitationLifetime)
	if err != nil {
		return err
	}
	c.Warn("Keep this one-time recovery invitation private. It expires and can only be used once.")
	c.Line(invitation)
	return nil
}
