package models

import "time"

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
