package policies

import (
	"context"

	"go.laravel.com/auth"

	"app/models"
	"app/registry"
)

func DiscoverRepositories() auth.Ability[models.User] {
	return accountAllows(registry.Resource{Type: "registry", Name: "catalog"}, "*", false)
}

func ViewRepository(name string) auth.Ability[models.User] {
	return accountAllows(registry.Resource{Type: "repository", Name: name}, "pull", true)
}

func DeleteRepositoryContent(name string) auth.Ability[models.User] {
	return accountAllows(registry.Resource{Type: "repository", Name: name}, "delete", true)
}

func accountAllows(resource registry.Resource, action string, hideDenial bool) auth.Ability[models.User] {
	return func(ctx context.Context, user *models.User) error {
		allowed, err := registry.AccountAllows(ctx, user, resource, action)
		if err != nil {
			return err
		}
		if allowed {
			return nil
		}
		if hideDenial {
			return auth.DenyAsNotFound()
		}
		return auth.DenyWithStatus(403)
	}
}
