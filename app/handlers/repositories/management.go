package repositories

import (
	"errors"
	"net/http"

	"github.com/distribution/reference"
	godigest "github.com/opencontainers/go-digest"
	"go.laravel.com/auth"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/policies"
	"github.com/eslym/registry-auth/app/registry"
	"github.com/eslym/registry-auth/app/services"
)

type DeleteTagInput struct {
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
}

func (f *DeleteTagInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Repository, rule.Required, rule.Max(255)),
		rule.Field(&f.Tag, rule.Required, rule.Max(128), rule.Regex(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)),
	)
}

type DeleteManifestInput struct {
	Repository string `json:"repository"`
	Digest     string `json:"digest"`
}

func (f *DeleteManifestInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Repository, rule.Required, rule.Max(255)),
		rule.Field(&f.Digest, rule.Required, rule.Max(255), rule.Regex(`^sha256:[a-f0-9]{64}$`)),
	)
}

func DeleteTag(r *web.Request) *web.Response {
	form, err := r.Validate[DeleteTagInput]()
	if err != nil {
		return web.Fail(err)
	}
	name, err := reference.WithName(form.Repository)
	if err != nil {
		return web.Invalid("repository", "Enter a valid repository name.")
	}
	if _, err := reference.WithTag(name, form.Tag); err != nil {
		return web.Invalid("tag", "Enter a valid tag name.")
	}
	if err := auth.Authorize(r, policies.DeleteRepositoryContent(form.Repository)); err != nil {
		user := models.CurrentUser(r)
		if dispatchErr := event.Dispatch(r, events.RepositoryTagDeletion{
			UserID: user.ID, Repository: form.Repository, Tag: form.Tag, Outcome: events.Failure,
		}); dispatchErr != nil {
			return web.Fail(errors.Join(err, dispatchErr))
		}
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	service := services.From(r).Registry
	if service == nil {
		return managementFailure(registry.ErrMaintenanceUnavailable)
	}
	if err := service.DeleteTag(r, user.ID, form.Repository, form.Tag); err != nil {
		return managementFailure(err)
	}

	inertia.Flash(r, "toast", "Tag deleted.")
	return web.Redirect("/repositories/" + form.Repository)
}

func DeleteManifest(r *web.Request) *web.Response {
	form, err := r.Validate[DeleteManifestInput]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := reference.WithName(form.Repository); err != nil {
		return web.Invalid("repository", "Enter a valid repository name.")
	}
	if _, err := godigest.Parse(form.Digest); err != nil {
		return web.Invalid("digest", "Enter a valid manifest digest.")
	}
	if err := auth.Authorize(r, policies.DeleteRepositoryContent(form.Repository)); err != nil {
		user := models.CurrentUser(r)
		if dispatchErr := event.Dispatch(r, events.RepositoryManifestDeletion{
			UserID: user.ID, Repository: form.Repository, Digest: form.Digest, Outcome: events.Failure,
		}); dispatchErr != nil {
			return web.Fail(errors.Join(err, dispatchErr))
		}
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	service := services.From(r).Registry
	if service == nil {
		return managementFailure(registry.ErrMaintenanceUnavailable)
	}
	if err := service.DeleteManifest(r, user.ID, form.Repository, form.Digest); err != nil {
		return managementFailure(err)
	}

	inertia.Flash(r, "toast", "Manifest deleted.")
	return web.Redirect("/repositories/" + form.Repository)
}

func managementFailure(err error) *web.Response {
	switch {
	case errors.Is(err, registry.ErrManagementDenied):
		return web.Abort(http.StatusForbidden)
	case errors.Is(err, registry.ErrMaintenanceUnavailable), errors.Is(err, registry.ErrMaintenanceBlocked):
		return web.Abort(http.StatusServiceUnavailable)
	case errors.Is(err, registry.ErrRegistryContentMissing):
		return web.Abort(http.StatusNotFound)
	default:
		return web.Fail(err)
	}
}
