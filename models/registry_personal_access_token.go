package models

type RegistryPersonalAccessToken struct {
	ID           string `json:"id"`
	SecretHash   []byte `json:"-" db:"secret_hash"`
	Subject      string `json:"subject"`
	ExpiresAt    int64  `json:"expires_at"`
	ScopeCeiling string `json:"scope_ceiling"`
	RevokedAt    *int64 `json:"revoked_at"`
}

func (RegistryPersonalAccessToken) TableName() string {
	return "registry_personal_access_tokens"
}
