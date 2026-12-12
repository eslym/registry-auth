package models

type OpaqueLoginRequest struct {
	ID                 string  `json:"id" db:"verifier"`
	Binding            string  `json:"binding"`
	UserID             *int64  `json:"user_id"`
	CredentialVerifier *string `json:"-" db:"credential_verifier"`
	AuthGeneration     int64   `json:"-" db:",default"`
	ServerLoginState   string  `json:"-" db:"expected_mac"`
	ExpiresAt          int64   `json:"expires_at"`
}

func (OpaqueLoginRequest) TableName() string { return "opaque_login_requests" }
