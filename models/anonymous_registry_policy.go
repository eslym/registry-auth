package models

type AnonymousRegistryPolicy struct {
	ID             int64  `json:"id"`
	Rules          string `json:"rules"`
	CatalogEnabled bool   `json:"catalog_enabled"`
}

func (AnonymousRegistryPolicy) TableName() string { return "anonymous_registry_policies" }
