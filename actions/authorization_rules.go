package actions

import (
	"context"
	"encoding/json"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/registry"
)

func ReplaceUserAuthorizationRules(ctx context.Context, actor, user *models.User, rules []registry.AuthorizationRule) error {
	if err := registry.ValidateRules(rules); err != nil {
		if auditErr := AuditAuthentication(ctx, fmt.Sprint(actor.ID), fmt.Sprint(user.ID), "authorization_rules.updated", "rejected"); auditErr != nil {
			return fmt.Errorf("%v; record policy audit: %w", err, auditErr)
		}
		return err
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := model.Query[models.UserAuthorizationRule]().WhereEq("user_id", user.ID).Get(ctx)
		if err != nil {
			return fmt.Errorf("read existing authorization rules: %w", err)
		}
		for i := range existing {
			if err := model.Delete(ctx, &existing[i]); err != nil {
				return fmt.Errorf("replace authorization rules: %w", err)
			}
		}
		for i, rule := range rules {
			actions, err := json.Marshal(rule.Actions)
			if err != nil {
				return fmt.Errorf("encode authorization actions: %w", err)
			}
			row := models.UserAuthorizationRule{
				UserID: user.ID, Position: i, Expression: rule.Expression, Actions: string(actions),
			}
			if err := model.Create(ctx, &row); err != nil {
				return fmt.Errorf("save authorization rule: %w", err)
			}
		}
		return nil
	})
	outcome := "success"
	if err != nil {
		outcome = "rejected"
	}
	if auditErr := AuditAuthentication(ctx, fmt.Sprint(actor.ID), fmt.Sprint(user.ID), "authorization_rules.updated", outcome); auditErr != nil {
		if err != nil {
			return fmt.Errorf("%w; record policy audit: %v", err, auditErr)
		}
		return fmt.Errorf("record policy audit: %w", auditErr)
	}
	if err != nil {
		return err
	}
	return nil
}
