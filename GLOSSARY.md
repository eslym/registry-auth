# Registry authentication

Access to the registry through browser sessions, personal credentials, and scoped registry credentials.

## Language

**Web session**:
An authenticated browser session belonging to a user, distinct from credentials used by registry clients.

**Personal access token (PAT)**:
A revocable user credential used by registry clients and automation to obtain registry access tokens.
_Avoid_: Account password, registry access token

**Registry access token**:
A short-lived bearer credential authorizing a registry client to perform specified registry operations.
_Avoid_: PAT, refresh token

**Anonymous access**:
Registry access without an authenticated user, permitted only by explicit policy.

**Catalog permission**:
Permission to discover repository names through the registry catalog, distinct from permission to pull repository content.

**Authorization rule**:
An ordered condition paired with explicit permitted actions; the first matching rule determines those actions, and no match denies access.

**PAT restriction**:
A limit on the operations permitted through a personal access token, which cannot expand its owner's permissions.

**Paused PAT**:
A personal access token temporarily barred from use until its owner explicitly resumes it.

**Enrollment invitation**:
A one-time invitation allowing an administrator-provisioned user to establish browser login credentials.
