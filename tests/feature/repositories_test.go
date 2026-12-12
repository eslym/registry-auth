package feature_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/database/factories"
	"github.com/eslym/registry-auth/tests"
)

func TestRepositoryBrowserUsesCurrentDiscoveryAndPullPolicies(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	observedAt := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
	repository := models.RegistryRepository{Name: "team/app", ObservedAt: observedAt}
	if err := model.Create(client.Context(), &repository); err != nil {
		t.Fatal(err)
	}
	manifest := models.RegistryManifest{
		Repository: "team/app", Digest: "sha256:abc", MediaType: "application/vnd.oci.image.index.v1+json",
		Size: 512, ObservedAt: observedAt,
	}
	if err := model.Create(client.Context(), &manifest); err != nil {
		t.Fatal(err)
	}
	tag := models.RegistryTag{Repository: "team/app", Tag: "stable", Digest: "sha256:abc", ObservedAt: observedAt}
	if err := model.Create(client.Context(), &tag); err != nil {
		t.Fatal(err)
	}
	child := models.RegistryManifestReference{
		Repository: "team/app", ManifestDigest: "sha256:abc", ChildDigest: "sha256:child",
		MediaType: "application/vnd.oci.image.manifest.v1+json", Size: 128, OS: "linux", Architecture: "arm64", ObservedAt: observedAt,
	}
	if err := model.Create(client.Context(), &child); err != nil {
		t.Fatal(err)
	}
	addBrowsePolicies(t, client.Context(), user.ID, "team/app")

	browser := client.ActingAs(&user)
	browser.Get("/repositories").
		AssertOK().
		AssertInertia("Repositories/Index").
		AssertProp("repositories.0.name", "team/app")
	browser.Get("/repositories/team/app").
		AssertOK().
		AssertInertia("Repositories/Show").
		AssertProp("repository.name", "team/app").
		AssertProp("tags.0.tag", "stable").
		AssertProp("manifests.0.media_type", "application/vnd.oci.image.index.v1+json").
		AssertProp("manifests.0.platforms.0", "linux/arm64")
}

func TestAdministratorCannotBrowseContentWithoutContentPolicy(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	repository := models.RegistryRepository{Name: "private/app", ObservedAt: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	if err := model.Create(client.Context(), &repository); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&admin).Get("/repositories").AssertForbidden()
	client.ActingAs(&admin).Get("/repositories/private/app").AssertNotFound()
}

func addBrowsePolicies(t *testing.T, ctx context.Context, userID int64, repository string) {
	t.Helper()
	first := models.UserAuthorizationRule{UserID: userID, Position: 0, Expression: `resource_type == "registry"`, Actions: `["*"]`}
	second := models.UserAuthorizationRule{UserID: userID, Position: 1, Expression: fmt.Sprintf(`resource_name == %q`, repository), Actions: `["pull"]`}
	for _, rule := range []*models.UserAuthorizationRule{&first, &second} {
		if err := model.Create(ctx, rule); err != nil {
			t.Fatal(err)
		}
	}
}
