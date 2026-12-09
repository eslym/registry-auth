package models

import "time"

type RegistryManifest struct {
	ID         int64      `json:"id"`
	Repository string     `json:"repository"`
	Digest     string     `json:"digest"`
	MediaType  string     `json:"media_type"`
	Size       int64      `json:"size"`
	AuthoredAt *time.Time `json:"authored_at"`
	ObservedAt time.Time  `json:"observed_at"`
	DeletedAt  *time.Time `json:"deleted_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
