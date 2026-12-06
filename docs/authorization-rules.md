# User authorization rules

Administrators manage each user's rules at that user's **Authorization rules** page. Rules are evaluated in their displayed order. The first expression that evaluates to `true` supplies the complete action list; an empty list is an explicit deny. If nothing matches, or evaluation fails, access is denied. Matching rules are never combined.

Rules use CEL with these variables:

| Variable | Type | Meaning |
| --- | --- | --- |
| `principal_id` | string | Stable application user ID, represented as text |
| `principal_name` | string | User's display name |
| `principal_email` | string | User's account email |
| `principal_groups` | list of strings | Group names; currently empty until group memberships are introduced |
| `resource_type` | string | Registry resource type, such as `repository` |
| `resource_name` | string | Registry resource name |
| `credential_kind` | string | Credential category, currently `pat` for personal access tokens |

Credential secrets, mutable image metadata, database access, network access, and filesystem access are not in the policy environment. Expressions must compile to boolean, may contain at most 4,096 bytes, and are evaluated with a 10-unit CEL cost limit. Invalid expressions cannot be saved; runtime errors and budget exhaustion deny.

Actions are explicit registry operations: `pull`, `push`, and `delete`. A policy grant remains bounded by the personal access token's own scope and the requested and issued registry access token scopes. Administrator status grants no content access.
