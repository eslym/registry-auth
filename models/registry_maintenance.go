package models

type RegistryMaintenance struct {
	ID            int64  `json:"id"`
	Blocked       bool   `json:"blocked"`
	Ready         bool   `json:"ready"`
	Actor         string `json:"actor"`
	Outcome       string `json:"outcome"`
	UpdatedAtUnix int64  `json:"updated_at_unix"`
}

func (RegistryMaintenance) TableName() string { return "registry_maintenance" }
