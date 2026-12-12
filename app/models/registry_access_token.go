package models

type RegistryAccessToken struct {
	ID               []byte `json:"-" db:"verifier"`
	Subject          string `json:"subject"`
	Service          string `json:"service"`
	ParentID         string `json:"parent_id"`
	ParentGeneration int64  `json:"-" db:",default"`
	ExpiresAt        int64  `json:"expires_at"`
	ScopeCeiling     string `json:"scope_ceiling"`
}

func (RegistryAccessToken) TableName() string {
	return "registry_access_tokens"
}
