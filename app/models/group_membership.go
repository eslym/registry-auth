package models

type GroupMembership struct {
	ID       int64 `json:"id"`
	UserID   int64 `json:"user_id"`
	GroupID  int64 `json:"group_id"`
	Position int   `json:"position"`
}
