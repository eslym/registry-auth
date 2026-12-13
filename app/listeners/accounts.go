package listeners

import (
	"context"

	laravel "go.laravel.com"

	"github.com/eslym/registry-auth/app/events"
)

var accountListeners = []laravel.Listener{
	laravel.ListenAtDispatch(func(ctx context.Context, e events.UserCreated) error {
		return record(ctx, user(e.ActorID), user(e.UserID), "user.created", events.Success)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.UserUpdate) error {
		name := "user.updated"
		if e.Disabling {
			name = "user.disabled"
		} else if e.Demoting {
			name = "user.demoted"
		}
		return record(ctx, user(e.ActorID), user(e.UserID), name, e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.UserDeletion) error {
		return record(ctx, user(e.ActorID), user(e.UserID), "user.deleted", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.EnrollmentInvitation) error {
		return record(ctx, user(e.ActorID), user(e.UserID), "invitation.issued", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.RecoveryInvitation) error {
		actor := literal("local-operator")
		if e.AdministratorID != nil {
			actor = user(*e.AdministratorID)
		}
		return record(ctx, actor, user(e.UserID), "account.recovery.invitation_issued", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.LocalRecovery) error {
		target := operatorTarget(e.UserID, e.Email, e.Outcome)
		return record(ctx, literal("local-operator"), target, "account.recovery.local", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.AdministratorBootstrap) error {
		target := operatorTarget(e.UserID, e.Email, e.Outcome)
		return record(ctx, literal("local-operator"), target, "bootstrap", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.BrowserAuthenticationRejected) error {
		target := literal("unknown")
		if e.UserID != nil {
			target = user(*e.UserID)
		}
		name := "login"
		switch e.Purpose {
		case events.Enrollment:
			name = "enrollment"
		case events.PasswordChange:
			name = "password.changed"
		case events.CredentialConfirmation:
			name = "credential.confirmed"
		}
		return record(ctx, literal("browser"), target, name, events.Rejected)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.EnrollmentCompleted) error {
		name := "enrollment"
		if e.Recovery {
			name = "account.recovery.completed"
		}
		return record(ctx, user(e.UserID), user(e.UserID), name, events.Success)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.UserLoggedIn) error {
		return record(ctx, user(e.UserID), user(e.UserID), "login", events.Success)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.CredentialConfirmed) error {
		return record(ctx, user(e.UserID), user(e.UserID), "credential.confirmed", events.Success)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.PasswordUpdate) error {
		return record(ctx, user(e.UserID), user(e.UserID), "password.changed", e.Outcome)
	}),
}

func operatorTarget(userID int64, email string, outcome events.Outcome) reference {
	if outcome == events.Success {
		return user(userID)
	}
	return literal(email)
}
