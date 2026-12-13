package events

type Outcome string

const (
	Success  Outcome = "success"
	Rejected Outcome = "rejected"
	Failure  Outcome = "failure"
)
