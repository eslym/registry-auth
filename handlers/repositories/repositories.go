package repositories

import (
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/registry"
)

type RepositorySummary struct {
	Name       string `json:"name"`
	ObservedAt string `json:"observed_at"`
}

type TagSummary struct {
	Tag    string `json:"tag"`
	Digest string `json:"digest"`
}

type ManifestSummary struct {
	Digest     string   `json:"digest"`
	MediaType  string   `json:"media_type"`
	Size       int64    `json:"size"`
	AuthoredAt *string  `json:"authored_at"`
	ObservedAt string   `json:"observed_at"`
	Platforms  []string `json:"platforms"`
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	allowed, err := registry.AccountAllows(r, user, registry.Resource{Type: "registry", Name: "catalog"}, "*")
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(403)
	}
	rows, err := model.Query[models.RegistryRepository]().WhereNull("deleted_at").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	repositories := make([]RepositorySummary, 0, len(rows))
	for _, row := range rows {
		allowed, err := registry.AccountAllows(r, user, registry.Resource{Type: "repository", Name: row.Name}, "pull")
		if err != nil {
			return web.Fail(err)
		}
		if allowed {
			repositories = append(repositories, RepositorySummary{Name: row.Name, ObservedAt: row.ObservedAt.Format("2006-01-02T15:04:05Z07:00")})
		}
	}
	return inertia.Render("Repositories/Index", inertia.Props{"repositories": repositories})
}

func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	name := r.PathValue("repository")
	if name == "" {
		return web.Abort(404)
	}
	allowed, err := registry.AccountAllows(r, user, registry.Resource{Type: "repository", Name: name}, "pull")
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(404)
	}
	repository, err := model.Query[models.RegistryRepository]().WhereEq("name", name).WhereNull("deleted_at").First(r)
	if err != nil {
		return web.Fail(err)
	}
	tags, err := model.Query[models.RegistryTag]().WhereEq("repository", name).WhereNull("deleted_at").OrderBy("tag").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	manifests, err := model.Query[models.RegistryManifest]().WhereEq("repository", name).WhereNull("deleted_at").OrderBy("digest").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	relationships, err := model.Query[models.RegistryManifestReference]().WhereEq("repository", name).OrderBy("manifest_digest").OrderBy("child_digest").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	platforms := make(map[string][]string, len(relationships))
	for _, relationship := range relationships {
		if relationship.OS == "" || relationship.Architecture == "" {
			continue
		}
		platform := relationship.OS + "/" + relationship.Architecture
		if relationship.Variant != "" {
			platform += "/" + relationship.Variant
		}
		platforms[relationship.ManifestDigest] = append(platforms[relationship.ManifestDigest], platform)
	}
	tagViews := make([]TagSummary, 0, len(tags))
	for _, tag := range tags {
		tagViews = append(tagViews, TagSummary{Tag: tag.Tag, Digest: tag.Digest})
	}
	manifestViews := make([]ManifestSummary, 0, len(manifests))
	for _, manifest := range manifests {
		authoredAt := (*string)(nil)
		if manifest.AuthoredAt != nil {
			value := manifest.AuthoredAt.Format("2006-01-02T15:04:05Z07:00")
			authoredAt = &value
		}
		availablePlatforms := platforms[manifest.Digest]
		if availablePlatforms == nil {
			availablePlatforms = []string{}
		}
		manifestViews = append(manifestViews, ManifestSummary{
			Digest: manifest.Digest, MediaType: manifest.MediaType, Size: manifest.Size,
			AuthoredAt: authoredAt, ObservedAt: manifest.ObservedAt.Format("2006-01-02T15:04:05Z07:00"),
			Platforms: unique(availablePlatforms),
		})
	}
	return inertia.Render("Repositories/Show", inertia.Props{
		"repository": RepositorySummary{Name: repository.Name, ObservedAt: repository.ObservedAt.Format("2006-01-02T15:04:05Z07:00")},
		"tags":       tagViews,
		"manifests":  manifestViews,
	})
}

func unique(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
