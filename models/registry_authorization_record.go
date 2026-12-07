package models

type RegistryAuthorizationRecord struct {
	ID                     []byte `json:"-" db:"verifier"`
	ParentID               string `json:"-" db:"parent_id"`
	UserID                 int64  `json:"user_id" db:"user_id"`
	UserName               string `json:"user_name" db:"user_name"`
	Subject                string `json:"subject"`
	Service                string `json:"service"`
	ExpiresAt              int64  `json:"expires_at"`
	ScopeCeiling           string `json:"scope_ceiling"`
	ParentScopeCeiling     string `json:"parent_scope_ceiling"`
	ParentExpiresAt        int64  `json:"parent_expires_at"`
	ParentRevokedAt        *int64 `json:"parent_revoked_at"`
	ParentMode             string `json:"-"`
	ParentRestrictionRules string `json:"-"`
}

func (RegistryAuthorizationRecord) TableName() string {
	return "registry_access_tokens"
}
