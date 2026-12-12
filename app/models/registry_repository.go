package models

import "time"

type RegistryRepository struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	ObservedAt time.Time  `json:"observed_at"`
	DeletedAt  *time.Time `json:"deleted_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
