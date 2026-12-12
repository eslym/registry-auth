package models

type EnrollmentInvitation struct {
	ID         string `json:"id" db:"verifier"`
	UserID     int64  `json:"user_id"`
	ExpiresAt  int64  `json:"expires_at"`
	ConsumedAt *int64 `json:"consumed_at"`
	Recovery   bool   `json:"-" db:",default"`
}

func (EnrollmentInvitation) TableName() string { return "enrollment_invitations" }
