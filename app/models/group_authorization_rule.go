package models

import "time"

type GroupAuthorizationRule struct {
	ID         int64     `json:"id"`
	GroupID    int64     `json:"group_id"`
	Position   int       `json:"position"`
	Expression string    `json:"expression"`
	Actions    string    `json:"actions"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
