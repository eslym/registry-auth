package models

type OpaqueLoginRequest struct {
	ID               string `json:"id" db:"verifier"`
	Binding          string `json:"binding"`
	UserID           *int64 `json:"user_id"`
	ServerLoginState string `json:"-" db:"expected_mac"`
	ExpiresAt        int64  `json:"expires_at"`
}

func (OpaqueLoginRequest) TableName() string { return "opaque_login_requests" }
