package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_05_000001_create_registry_personal_access_tokens", Run: createRegistryPersonalAccessTokens},
	{Name: "2026_12_05_000002_create_registry_access_tokens", Run: createRegistryAccessTokens},
	{Name: "2026_12_05_000003_create_browser_authentication", Run: createBrowserAuthentication},
	{Name: "2026_12_05_000004_create_opaque_login_requests", Run: createOpaqueLoginRequests},
	{Name: "2026_12_06_000001_create_user_authorization_rules", Run: createUserAuthorizationRules},
	{Name: "2026_12_06_000002_create_groups", Run: createGroups},
	{Name: "2026_12_06_000003_create_group_memberships", Run: createGroupMemberships},
	{Name: "2026_12_06_000004_create_group_authorization_rules", Run: createGroupAuthorizationRules},
	{Name: "2026_12_07_000001_add_pat_management", Run: addPATManagement},
	{Name: "2026_12_08_000001_add_pat_pause_generation", Run: addPATPauseGeneration},
	{Name: "2026_12_08_000002_add_account_recovery", Run: addAccountRecovery},
	{Name: "2026_12_09_000001_create_anonymous_registry_policies", Run: createAnonymousRegistryPolicies},
	{Name: "2026_12_09_000002_create_registry_browsing_projection", Run: createRegistryBrowsingProjection},
	{Name: "2026_12_09_000003_create_registry_maintenance", Run: createRegistryMaintenance},
	{Name: "2026_12_13_000001_add_audit_subjects", Run: addAuditSubjects},
}
