package models

import "time"

type UserAuthorizationRule struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	Position   int       `json:"position"`
	Expression string    `json:"expression"`
	Actions    string    `json:"actions"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
