package models

type SecurityAuditEvent struct {
	ID         int64  `json:"id"`
	Actor      string `json:"actor"`
	Target     string `json:"target"`
	Event      string `json:"event"`
	Outcome    string `json:"outcome"`
	OccurredAt int64  `json:"occurred_at"`
}

func (SecurityAuditEvent) TableName() string { return "security_audit_events" }
