package models

type BrowserAuthSetup struct {
	ID          int64  `json:"id"`
	KeyMaterial string `json:"-"`
}

func (BrowserAuthSetup) TableName() string { return "browser_auth_setup" }
