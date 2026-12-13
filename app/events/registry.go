package events

type RepositoryTagDeletion struct {
	UserID     int64
	Repository string
	Tag        string
	Outcome    Outcome
}

type RepositoryManifestDeletion struct {
	UserID     int64
	Repository string
	Digest     string
	Outcome    Outcome
}

type RegistryMaintenanceTransition struct {
	UserID  int64
	Blocked bool
	Outcome Outcome
}

type RegistryGarbageCollection struct {
	UserID  int64
	Outcome Outcome
}
