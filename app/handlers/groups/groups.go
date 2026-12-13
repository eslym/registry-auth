package groups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/events"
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
		return deniedMutation(r, events.GroupCreated{ActorID: actorID(actor), Outcome: events.Rejected}, err)
	}
	input, err := r.Validate[GroupInput]()
	if err != nil {
		return rejectMutation(r, events.GroupCreated{ActorID: actor.ID, Outcome: events.Rejected}, err)
	}
	group := models.Group{Name: input.Name}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &group); err != nil {
			return err
		}
		return event.Dispatch(ctx, events.GroupCreated{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Success})
	})
	if err != nil {
		return rejectMutation(r, events.GroupCreated{ActorID: actor.ID, Outcome: events.Rejected}, err)
	}
	return web.Redirect("/admin/groups")
}

func Update(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return deniedMutation(r, events.GroupUpdated{ActorID: actorID(actor), GroupID: routeID(r.PathValue("group")), Outcome: events.Rejected}, err)
	}
	group, err := model.FromRoute[models.Group](r, "group")
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[GroupInput]()
	if err != nil {
		return rejectMutation(r, events.GroupUpdated{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Rejected}, err)
	}
	group.Name = input.Name
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Save(ctx, &group); err != nil {
			return err
		}
		return event.Dispatch(ctx, events.GroupUpdated{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Success})
	})
	if err != nil {
		return rejectMutation(r, events.GroupUpdated{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Rejected}, err)
	}
	return web.Redirect("/admin/groups")
}

func Destroy(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return deniedMutation(r, events.GroupDeleted{ActorID: actorID(actor), GroupID: routeID(r.PathValue("group")), Outcome: events.Rejected}, err)
	}
	group, err := model.FromRoute[models.Group](r, "group")
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Delete(ctx, &group); err != nil {
			return err
		}
		return event.Dispatch(ctx, events.GroupDeleted{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Success})
	})
	if err != nil {
		return rejectMutation(r, events.GroupDeleted{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Rejected}, err)
	}
	return web.Redirect("/admin/groups")
}

func UpdateAuthorizationRules(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerGroups()); err != nil {
		return deniedMutation(r, events.GroupAuthorizationRulesUpdated{ActorID: actorID(actor), GroupID: routeID(r.PathValue("group")), Outcome: events.Rejected}, err)
	}
	group, err := model.FromRoute[models.Group](r, "group")
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[GroupRulesInput]()
	if err != nil {
		return rejectMutation(r, events.GroupAuthorizationRulesUpdated{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Rejected}, err)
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
		return event.Dispatch(ctx, events.GroupAuthorizationRulesUpdated{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Success})
	})
	if err != nil {
		return rejectMutation(r, events.GroupAuthorizationRulesUpdated{ActorID: actor.ID, GroupID: group.ID, Outcome: events.Rejected}, err)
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
		return deniedMutation(r, events.GroupMembershipsUpdated{ActorID: actorID(actor), UserID: routeID(r.PathValue("user")), Outcome: events.Rejected}, err)
	}
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[MembershipInput]()
	if err != nil {
		return rejectMutation(r, events.GroupMembershipsUpdated{ActorID: actor.ID, UserID: user.ID, Outcome: events.Rejected}, err)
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
		return event.Dispatch(ctx, events.GroupMembershipsUpdated{ActorID: actor.ID, UserID: user.ID, Outcome: events.Success})
	})
	if err != nil {
		return rejectMutation(r, events.GroupMembershipsUpdated{ActorID: actor.ID, UserID: user.ID, Outcome: events.Rejected}, err)
	}
	return web.Redirect("/admin/groups")
}

func rejectMutation(r *web.Request, rejected any, cause error) *web.Response {
	if err := event.Dispatch(r, rejected); err != nil {
		return web.Fail(fmt.Errorf("%w; dispatch rejection: %v", cause, err))
	}
	return web.Fail(cause)
}

func deniedMutation(r *web.Request, rejected any, cause error) *web.Response {
	var denial *auth.Denial
	if !errors.As(cause, &denial) {
		return web.Fail(cause)
	}
	return rejectMutation(r, rejected, cause)
}

func actorID(actor *models.User) int64 {
	if actor == nil {
		return 0
	}
	return actor.ID
}

func routeID(value string) int64 {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}
