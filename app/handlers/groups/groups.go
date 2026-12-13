package groups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/registry"
)

type GroupInput struct {
	Name string `json:"name"`
}

func (f *GroupInput) Rules(r *web.Request) (validation.Rules, error) {
	unique := model.Unique[models.Group]()
	if r.PathValue("group") != "" {
		group, err := model.FromRoute[models.Group](r, "group")
		if err != nil {
			return validation.Rules{}, err
		}
		unique = unique.Ignore(group)
	}
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Min(2), rule.Max(255), unique)), nil
}

type GroupRulesInput struct {
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
}

func (f *GroupRulesInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.AuthorizationRules, registry.ValidAuthorizationRules{}))
}

type MembershipInput struct {
	GroupIDs []int64 `json:"group_ids"`
}

func (f *MembershipInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.GroupIDs, rule.Max(registry.MaxGroups), rule.Each(rule.Distinct, model.Exists[models.Group]())))
}

type GroupView struct {
	models.Group
	Rules []registry.AuthorizationRule `json:"rules"`
}

type UserView struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	GroupIDs []int64 `json:"group_ids"`
}

func Index(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return web.Fail(err)
	}
	rows, err := model.Query[models.Group]().OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	groupIDs := make([]int64, len(rows))
	for i, group := range rows {
		groupIDs[i] = group.ID
	}
	rulesByGroup, err := registry.GroupAuthorizationRulesForGroups(r, groupIDs)
	if err != nil {
		return web.Fail(err)
	}
	groups := make([]GroupView, 0, len(rows))
	for _, group := range rows {
		groups = append(groups, GroupView{Group: group, Rules: rulesByGroup[group.ID]})
	}
	userRows, err := model.Query[models.User]().OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	membershipRows, err := model.Query[models.GroupMembership]().OrderBy("user_id").OrderBy("position").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	groupIDsByUser := make(map[int64][]int64, len(userRows))
	for _, membership := range membershipRows {
		groupIDsByUser[membership.UserID] = append(groupIDsByUser[membership.UserID], membership.GroupID)
	}
	users := make([]UserView, 0, len(userRows))
	for _, user := range userRows {
		view := UserView{ID: user.ID, Name: user.Name, Email: user.Email, GroupIDs: groupIDsByUser[user.ID]}
		if view.GroupIDs == nil {
			view.GroupIDs = []int64{}
		}
		users = append(users, view)
	}
	return inertia.Render("Groups/Index", inertia.Props{"groups": groups, "users": users})
}

func Store(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return deniedMutation(r, actor, "groups", "groups.created", err)
	}
	input, err := r.Validate[GroupInput]()
	if err != nil {
		return rejectAudit(r, actor, "groups", "groups.created", err)
	}
	group := models.Group{Name: input.Name}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &group); err != nil {
			return err
		}
		return actions.AuditAuthentication(ctx, models.AuditUser(actor.ID), models.AuditGroup(group.ID), "groups.created", "success")
	})
	if err != nil {
		return rejectAudit(r, actor, "groups", "groups.created", err)
	}
	return web.Redirect("/admin/groups")
}

func Update(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return deniedMutation(r, actor, auditTargetID(r.PathValue("group"), models.AuditGroup), "groups.updated", err)
	}
	group, err := model.FromRoute[models.Group](r, "group")
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[GroupInput]()
	if err != nil {
		return rejectAudit(r, actor, models.AuditGroup(group.ID), "groups.updated", err)
	}
	group.Name = input.Name
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Save(ctx, &group); err != nil {
			return err
		}
		return actions.AuditAuthentication(ctx, models.AuditUser(actor.ID), models.AuditGroup(group.ID), "groups.updated", "success")
	})
	if err != nil {
		return rejectAudit(r, actor, models.AuditGroup(group.ID), "groups.updated", err)
	}
	return web.Redirect("/admin/groups")
}

func Destroy(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return deniedMutation(r, actor, auditTargetID(r.PathValue("group"), models.AuditGroup), "groups.deleted", err)
	}
	group, err := model.FromRoute[models.Group](r, "group")
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Delete(ctx, &group); err != nil {
			return err
		}
		return actions.AuditAuthentication(ctx, models.AuditUser(actor.ID), models.AuditGroup(group.ID), "groups.deleted", "success")
	})
	if err != nil {
		return rejectAudit(r, actor, models.AuditGroup(group.ID), "groups.deleted", err)
	}
	return web.Redirect("/admin/groups")
}

func UpdateAuthorizationRules(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return deniedMutation(r, actor, auditTargetID(r.PathValue("group"), models.AuditGroup), "group_authorization_rules.updated", err)
	}
	group, err := model.FromRoute[models.Group](r, "group")
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[GroupRulesInput]()
	if err != nil {
		return rejectAudit(r, actor, models.AuditGroup(group.ID), "group_authorization_rules.updated", err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		existing, err := model.Query[models.GroupAuthorizationRule]().WhereEq("group_id", group.ID).Get(ctx)
		if err != nil {
			return err
		}
		for i := range existing {
			if err := model.Delete(ctx, &existing[i]); err != nil {
				return err
			}
		}
		for i, item := range input.AuthorizationRules {
			encoded, err := json.Marshal(item.Actions)
			if err != nil {
				return err
			}
			row := models.GroupAuthorizationRule{GroupID: group.ID, Position: i, Expression: item.Expression, Actions: string(encoded)}
			if err := model.Create(ctx, &row); err != nil {
				return err
			}
		}
		return actions.AuditAuthentication(ctx, models.AuditUser(actor.ID), models.AuditGroup(group.ID), "group_authorization_rules.updated", "success")
	})
	if err != nil {
		return rejectAudit(r, actor, models.AuditGroup(group.ID), "group_authorization_rules.updated", err)
	}
	return web.Redirect("/admin/groups")
}

func PreviewAuthorizationRules(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return web.Fail(err)
	}
	group, err := model.FromRoute[models.Group](r, "group")
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[GroupPreviewInput]()
	if err != nil {
		return web.Fail(err)
	}
	user, err := model.Find[models.User](r, input.UserID)
	if err != nil {
		return web.Fail(err)
	}
	userRules, groups, _, err := registry.AccountAuthorizationPolicy(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	for i := range groups {
		if groups[i].Name == group.Name {
			groups[i].Rules = input.AuthorizationRules
			break
		}
	}
	result, err := registry.EvaluateAccount(userRules, groups, registry.AuthorizationContext{
		Principal:  registry.Principal{ID: fmt.Sprint(input.UserID), Name: user.Name, Email: user.Email},
		Resource:   registry.Resource{Type: input.ResourceType, Name: input.ResourceName},
		Credential: registry.Credential{Kind: input.CredentialKind},
	})
	if err != nil {
		return web.Invalid("rules", "Policy evaluation failed; access is denied.")
	}
	return web.JSON(map[string]any{"matched": result.Matched, "actions": result.Actions, "index": result.Index})
}

type GroupPreviewInput struct {
	UserID             int64                        `json:"user_id"`
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
	ResourceType       string                       `json:"resource_type"`
	ResourceName       string                       `json:"resource_name"`
	CredentialKind     string                       `json:"credential_kind"`
}

func (f *GroupPreviewInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.UserID, rule.Required, model.Exists[models.User]()),
		rule.Field(&f.AuthorizationRules, registry.ValidAuthorizationRules{}),
		rule.Field(&f.ResourceType, rule.Required, rule.Max(64)),
		rule.Field(&f.ResourceName, rule.Required, rule.Max(255)),
		rule.Field(&f.CredentialKind, rule.Required, rule.In("pat")),
	)
}

func UpdateUserMemberships(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return deniedMutation(r, actor, auditTargetID(r.PathValue("user"), models.AuditUser), "group_memberships.updated", err)
	}
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[MembershipInput]()
	if err != nil {
		return rejectAudit(r, actor, models.AuditUser(user.ID), "group_memberships.updated", err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		existing, err := model.Query[models.GroupMembership]().WhereEq("user_id", user.ID).Get(ctx)
		if err != nil {
			return err
		}
		for i := range existing {
			if err := model.Delete(ctx, &existing[i]); err != nil {
				return err
			}
		}
		for i, groupID := range input.GroupIDs {
			row := models.GroupMembership{UserID: user.ID, GroupID: groupID, Position: i}
			if err := model.Create(ctx, &row); err != nil {
				return err
			}
		}
		return actions.AuditAuthentication(ctx, models.AuditUser(actor.ID), models.AuditUser(user.ID), "group_memberships.updated", "success")
	})
	if err != nil {
		return rejectAudit(r, actor, models.AuditUser(user.ID), "group_memberships.updated", err)
	}
	return web.Redirect("/admin/groups")
}

func rejectAudit(r *web.Request, actor *models.User, target, event string, cause error) *web.Response {
	if err := actions.AuditAuthentication(r, models.AuditUser(actor.ID), target, event, "rejected"); err != nil {
		return web.Fail(fmt.Errorf("%w; record rejected audit: %v", cause, err))
	}
	return web.Fail(cause)
}

func deniedMutation(r *web.Request, actor *models.User, target, event string, cause error) *web.Response {
	var denial *auth.Denial
	if !errors.As(cause, &denial) {
		return web.Fail(cause)
	}
	actorID := "anonymous"
	if actor != nil {
		actorID = models.AuditUser(actor.ID)
	}
	if err := actions.AuditAuthentication(r, actorID, target, event, "rejected"); err != nil {
		return web.Fail(fmt.Errorf("%w; record rejected audit: %v", cause, err))
	}
	return web.Fail(cause)
}

func auditTargetID(value string, format func(int64) string) string {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return "unknown"
	}
	return format(id)
}
