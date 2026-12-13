package events

type GroupCreated struct {
	ActorID int64
	GroupID int64
	Outcome Outcome
}

type GroupUpdated GroupCreated
type GroupDeleted GroupCreated
type GroupAuthorizationRulesUpdated GroupCreated

type GroupMembershipsUpdated struct {
	ActorID int64
	UserID  int64
	Outcome Outcome
}

type UserAuthorizationRulesUpdated struct {
	ActorID int64
	UserID  int64
	Outcome Outcome
}

type AnonymousPolicyUpdated struct {
	ActorID int64
	Outcome Outcome
}

type PersonalAccessTokenCreated struct {
	ActorID int64
	TokenID string
	Outcome Outcome
}

type PersonalAccessTokenRevoked PersonalAccessTokenCreated
type PersonalAccessTokenPaused PersonalAccessTokenCreated
type PersonalAccessTokenResumed PersonalAccessTokenCreated
