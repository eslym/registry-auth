package personalaccesstokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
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
	"github.com/eslym/registry-auth/app/services"
)

type StoreInput struct {
	Name               string                          `json:"name"`
	ExpiresAt          validation.Sometimes[time.Time] `json:"expires_at"`
	Mode               string                          `json:"mode"`
	AuthorizationRules []registry.AuthorizationRule    `json:"rules"`
}

func (f *StoreInput) Rules(r *web.Request) (validation.Rules, error) {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Mode, rule.Required, rule.In("inherit", "restricted")),
		rule.Field(&f.ExpiresAt, rule.Required, rule.After(date.Now(r)), rule.BeforeOrEqual(date.Now(r).Add(365*24*time.Hour))),
		rule.Field(&f.AuthorizationRules, validRestrictions{mode: f.Mode}),
	), nil
}

type validRestrictions struct{ mode string }

func (validRestrictions) Implicit() bool { return true }
func (v validRestrictions) Validate(_ context.Context, field validation.Field) error {
	rules, _ := field.Value.([]registry.AuthorizationRule)
	if v.mode == "restricted" && (rules == nil || registry.ValidateRules(rules) != nil) {
		return field.Fail("Provide valid ordered restrictions; no matching rule denies access.")
	}
	if v.mode == "inherit" && len(rules) != 0 {
		return field.Fail("Inherited permissions cannot also contain restrictions.")
	}
	return nil
}

type tokenDetails struct {
	ID        string                       `json:"id"`
	Name      string                       `json:"name"`
	ExpiresAt int64                        `json:"expires_at"`
	RevokedAt *int64                       `json:"revoked_at"`
	PausedAt  *int64                       `json:"paused_at"`
	Mode      string                       `json:"mode"`
	Rules     []registry.AuthorizationRule `json:"rules"`
}

type lifecycleConflict string

func (e lifecycleConflict) Error() string { return "personal access token cannot be " + string(e) }
func (lifecycleConflict) StatusCode() int { return http.StatusConflict }

func details(token models.RegistryPersonalAccessToken) (tokenDetails, error) {
	rules := []registry.AuthorizationRule{}
	if err := json.Unmarshal([]byte(token.RestrictionRules), &rules); err != nil {
		return tokenDetails{}, err
	}
	return tokenDetails{ID: token.ID, Name: token.Name, ExpiresAt: token.ExpiresAt, RevokedAt: token.RevokedAt, PausedAt: token.PausedAt, Mode: token.Mode, Rules: rules}, nil
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	rows, err := model.Query[models.RegistryPersonalAccessToken]().WhereEq("user_id", user.ID).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	tokens := make([]tokenDetails, 0, len(rows))
	for _, row := range rows {
		token, err := details(row)
		if err != nil {
			return web.Fail(err)
		}
		tokens = append(tokens, token)
	}
	confirmedUser, _ := r.Session().Value[int64]("opaque_confirmed_user")
	confirmedAt, _ := r.Session().Value[int64]("opaque_confirmed_at")
	confirmedGeneration, _ := r.Session().Value[int64]("opaque_confirmed_generation")
	fresh, err := auth.Can(r, models.CreatePersonalAccessToken(confirmedUser, confirmedAt, confirmedGeneration))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("PersonalAccessTokens/Index", inertia.Props{
		"tokens": tokens, "defaultExpiry": date.Now(r).Add(services.From(r).PATLifetime).UTC().Format(time.RFC3339),
		"maxExpiry":           date.Now(r).Add(365 * 24 * time.Hour).UTC().Format(time.RFC3339),
		"freshAuthentication": fresh,
	})
}

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	confirmedUser, _ := r.Session().Value[int64]("opaque_confirmed_user")
	confirmedAt, _ := r.Session().Value[int64]("opaque_confirmed_at")
	confirmedGeneration, _ := r.Session().Value[int64]("opaque_confirmed_generation")
	if err := auth.Authorize(r, models.CreatePersonalAccessToken(confirmedUser, confirmedAt, confirmedGeneration)); err != nil {
		if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenCreated{ActorID: user.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
		}
		return web.Fail(err)
	}
	input, err := r.Validate[StoreInput]()
	if err != nil {
		if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenCreated{ActorID: user.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
		}
		return web.Fail(err)
	}
	expiresAt := date.Now(r).Add(services.From(r).PATLifetime)
	if value, present := input.ExpiresAt.Get(); present {
		expiresAt = value
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return web.Fail(err)
	}
	raw := base64.RawURLEncoding.EncodeToString(secret)
	verifier := sha256.Sum256([]byte(raw))
	rules := input.AuthorizationRules
	if rules == nil {
		rules = []registry.AuthorizationRule{}
	}
	encoded, err := json.Marshal(rules)
	if err != nil {
		return web.Fail(err)
	}
	token := models.RegistryPersonalAccessToken{
		ID: rand.Text(), SecretHash: verifier[:], UserID: &user.ID,
		Name: input.Name, Subject: user.Email, ExpiresAt: expiresAt.Unix(), Mode: input.Mode, RestrictionRules: string(encoded),
		ScopeCeiling: "repository:*:pull,push,delete registry:catalog:*",
	}
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, user.ID)
		if err != nil {
			return err
		}
		if err := auth.AuthorizeFor(ctx, &current, models.CreatePersonalAccessToken(confirmedUser, confirmedAt, confirmedGeneration)); err != nil {
			return err
		}
		token.Subject = current.Email
		if err := model.Create(ctx, &token); err != nil {
			return err
		}
		return event.Dispatch(ctx, events.PersonalAccessTokenCreated{ActorID: user.ID, TokenID: token.ID, Outcome: events.Success})
	})
	if err != nil {
		return web.Fail(err)
	}
	safe, err := details(token)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"token": safe, "secret": raw}).WithStatus(201)
}

func Show(r *web.Request) *web.Response {
	token, err := model.FromRoute[models.RegistryPersonalAccessToken](r, "pat")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManagePersonalAccessToken(&token)); err != nil {
		return web.Fail(err)
	}
	safe, err := details(token)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(safe)
}

func Destroy(r *web.Request) *web.Response {
	token, err := model.FromRoute[models.RegistryPersonalAccessToken](r, "pat")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManagePersonalAccessToken(&token)); err != nil {
		if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenRevoked{ActorID: models.CurrentUser(r).ID, TokenID: token.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
		}
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		changed, err := model.Query[models.RegistryPersonalAccessToken]().WhereEq("id", token.ID).WhereEq("user_id", user.ID).WhereNull("revoked_at").
			Update(ctx, db.Values{"revoked_at": date.Now(ctx).Unix()})
		if err != nil {
			return err
		}
		if changed != 1 {
			return lifecycleConflict("revoked")
		}
		return event.Dispatch(ctx, events.PersonalAccessTokenRevoked{ActorID: user.ID, TokenID: token.ID, Outcome: events.Success})
	})
	if err != nil {
		if errors.Is(err, lifecycleConflict("revoked")) {
			if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenRevoked{ActorID: user.ID, TokenID: token.ID, Outcome: events.Rejected}); dispatchErr != nil {
				return web.Fail(dispatchErr)
			}
		}
		return web.Fail(err)
	}
	return web.Redirect("/profile/tokens")
}

func Pause(r *web.Request) *web.Response {
	token, err := model.FromRoute[models.RegistryPersonalAccessToken](r, "pat")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManagePersonalAccessToken(&token)); err != nil {
		if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenPaused{ActorID: models.CurrentUser(r).ID, TokenID: token.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
		}
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	now := date.Now(r).Unix()
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		changed, err := model.Query[models.RegistryPersonalAccessToken]().
			WhereEq("id", token.ID).WhereEq("user_id", user.ID).
			WhereNull("revoked_at").WhereNull("paused_at").WhereGt("expires_at", now).
			Update(ctx, db.Values{"paused_at": now, "generation": db.Raw("generation + 1")})
		if err != nil {
			return err
		}
		if changed != 1 {
			return lifecycleConflict("paused")
		}
		return event.Dispatch(ctx, events.PersonalAccessTokenPaused{ActorID: user.ID, TokenID: token.ID, Outcome: events.Success})
	})
	if err != nil {
		if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenPaused{ActorID: user.ID, TokenID: token.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
		}
		return web.Fail(err)
	}
	return lifecycleResponse(r, token.ID)
}

func lifecycleResponse(r *web.Request, id string) *web.Response {
	if !r.ExpectsJSON() {
		return web.Redirect("/profile/tokens")
	}
	token, err := model.Find[models.RegistryPersonalAccessToken](r, id)
	if err != nil {
		return web.Fail(err)
	}
	safe, err := details(token)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"token": safe})
}

func Resume(r *web.Request) *web.Response {
	token, err := model.FromRoute[models.RegistryPersonalAccessToken](r, "pat")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManagePersonalAccessToken(&token)); err != nil {
		if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenResumed{ActorID: models.CurrentUser(r).ID, TokenID: token.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
		}
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	confirmedUser, _ := r.Session().Value[int64]("opaque_confirmed_user")
	confirmedAt, _ := r.Session().Value[int64]("opaque_confirmed_at")
	confirmedGeneration, _ := r.Session().Value[int64]("opaque_confirmed_generation")
	if err := auth.Authorize(r, models.CreatePersonalAccessToken(confirmedUser, confirmedAt, confirmedGeneration)); err != nil {
		if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenResumed{ActorID: user.ID, TokenID: token.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
		}
		return web.Fail(err)
	}
	now := date.Now(r).Unix()
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		currentUser, err := model.Find[models.User](ctx, user.ID)
		if err != nil {
			return err
		}
		if err := auth.AuthorizeFor(ctx, &currentUser, models.CreatePersonalAccessToken(confirmedUser, confirmedAt, confirmedGeneration)); err != nil {
			return err
		}
		current, err := model.Find[models.RegistryPersonalAccessToken](ctx, token.ID)
		if err != nil {
			return err
		}
		if current.UserID == nil || *current.UserID != user.ID ||
			current.PausedAt == nil || current.RevokedAt != nil || now >= current.ExpiresAt {
			return lifecycleConflict("resumed")
		}
		changed, err := model.Query[models.RegistryPersonalAccessToken]().
			WhereEq("id", token.ID).WhereEq("user_id", user.ID).
			WhereNotNull("paused_at").WhereNull("revoked_at").WhereGt("expires_at", now).
			Update(ctx, db.Values{"paused_at": nil})
		if err != nil {
			return err
		}
		if changed != 1 {
			return lifecycleConflict("resumed")
		}
		return event.Dispatch(ctx, events.PersonalAccessTokenResumed{ActorID: user.ID, TokenID: token.ID, Outcome: events.Success})
	})
	if err != nil {
		if dispatchErr := event.Dispatch(r, events.PersonalAccessTokenResumed{ActorID: user.ID, TokenID: token.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
		}
		return web.Fail(err)
	}
	return lifecycleResponse(r, token.ID)
}
