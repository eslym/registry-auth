package registry

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/distribution/distribution/v3"
	repositorymiddleware "github.com/distribution/distribution/v3/registry/middleware/repository"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"go.laravel.com/db"
)

func init() {
	if err := repositorymiddleware.Register("application_projection", func(_ context.Context, repository distribution.Repository, options map[string]any) (distribution.Repository, error) {
		database, ok := options["database"].(*db.DB)
		if !ok {
			return nil, fmt.Errorf("application projection requires a database connection")
		}
		status, ok := options["status"].(*projectionStatus)
		if !ok {
			return nil, fmt.Errorf("application projection requires reconciliation status")
		}
		return &projectionRepository{Repository: repository, database: database, status: status}, nil
	}); err != nil {
		panic(err)
	}
}

type projectionRepository struct {
	distribution.Repository
	database *db.DB
	status   *projectionStatus
}

func (r *projectionRepository) Tags(ctx context.Context) distribution.TagService {
	return &projectionTagService{
		TagService: r.Repository.Tags(ctx),
		database:   r.database,
		status:     r.status,
		repository: r.Named().Name(),
	}
}

type projectionTagService struct {
	distribution.TagService
	database   *db.DB
	status     *projectionStatus
	repository string
}

func (s *projectionTagService) Tag(ctx context.Context, tag string, descriptor v1.Descriptor) error {
	if err := s.TagService.Tag(ctx, tag, descriptor); err != nil {
		return err
	}
	if err := projectTagAssignment(s.database.Context(ctx), s.repository, tag, descriptor); err != nil {
		s.status.set("failed")
		slog.ErrorContext(ctx, "registry tag projection failed", "repository", s.repository, "status", "failed")
	}
	return nil
}

func (s *projectionTagService) Untag(ctx context.Context, tag string) error {
	if err := s.TagService.Untag(ctx, tag); err != nil {
		return err
	}
	if err := projectTagDeletion(s.database.Context(ctx), s.repository, tag); err != nil {
		s.status.set("failed")
		slog.ErrorContext(ctx, "registry tag deletion projection failed", "repository", s.repository, "status", "failed")
	}
	return nil
}
