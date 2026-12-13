package events

const (
	RejectedLastAdministrator Outcome = "rejected_last_administrator"
	RejectedAlreadyEnrolled   Outcome = "rejected_already_enrolled"
	RejectedDisabledAccount   Outcome = "rejected_disabled_account"
	RejectedIneligible        Outcome = "rejected_ineligible"
	RejectedUnauthorized      Outcome = "rejected_unauthorized"
)

type UserCreated struct {
	ActorID, UserID int64
}

type UserUpdate struct {
	ActorID, UserID     int64
	Disabling, Demoting bool
	Outcome             Outcome
}

type UserDeletion struct {
	ActorID, UserID int64
	Outcome         Outcome
}

type EnrollmentInvitation struct {
	ActorID, UserID int64
	Outcome         Outcome
}

type RecoveryInvitation struct {
	AdministratorID *int64
	UserID          int64
	Outcome         Outcome
}

type LocalRecovery struct {
	UserID  int64
	Email   string
	Outcome Outcome
}

type AdministratorBootstrap struct {
	UserID  int64
	Email   string
	Outcome Outcome
}

type AuthenticationPurpose uint8

const (
	Login AuthenticationPurpose = iota
	Enrollment
	PasswordChange
	CredentialConfirmation
)

type BrowserAuthenticationRejected struct {
	Purpose AuthenticationPurpose
	UserID  *int64
}

type EnrollmentCompleted struct {
	UserID   int64
	Recovery bool
}

type UserLoggedIn struct {
	UserID int64
}

type CredentialConfirmed struct {
	UserID int64
}

type PasswordUpdate struct {
	UserID  int64
	Outcome Outcome
}
