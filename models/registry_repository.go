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

type RegistryTag struct {
	ID         int64      `json:"id"`
	Repository string     `json:"repository"`
	Tag        string     `json:"tag"`
	Digest     string     `json:"digest"`
	ObservedAt time.Time  `json:"observed_at"`
	DeletedAt  *time.Time `json:"deleted_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type RegistryManifestReference struct {
	ID             int64     `json:"id"`
	Repository     string    `json:"repository"`
	ManifestDigest string    `json:"manifest_digest"`
	ChildDigest    string    `json:"child_digest"`
	MediaType      string    `json:"media_type"`
	Size           int64     `json:"size"`
	OS             string    `json:"os"`
	Architecture   string    `json:"architecture"`
	Variant        string    `json:"variant"`
	ObservedAt     time.Time `json:"observed_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
