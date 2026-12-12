package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
)

type Group struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func AdministerGroups() auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user.Administrator)
	}
}
