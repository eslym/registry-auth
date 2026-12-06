# Authorization rules

Administrators manage a user's rules on that account's **Authorization rules** page and group rules on the **Groups** page. The effective account policy checks the user's rules first, then each group's rules in explicit membership order. Rules within each policy are evaluated in displayed order. The first expression that evaluates to `true` supplies the complete action list; an empty list is an explicit deny. If nothing matches, or evaluation fails, access is denied. Matching rules are never combined.

Rules use CEL with these variables:

| Variable | Type | Meaning |
| --- | --- | --- |
| `principal_id` | string | Stable application user ID, represented as text |
| `principal_name` | string | User's display name |
| `principal_email` | string | User's account email |
| `principal_groups` | list of strings | Group names in the user's explicit membership order |
| `resource_type` | string | Registry resource type, such as `repository` |
| `resource_name` | string | Registry resource name |
| `credential_kind` | string | Credential category, currently `pat` for personal access tokens |

Credential secrets, mutable image metadata, database access, network access, and filesystem access are not in the policy environment. Expressions must compile to boolean, may contain at most 4,096 bytes, and each user or group policy may contain at most 64 rules. A user may belong to at most 64 groups, so the flattened account policy is bounded at 4,160 rules. That count bound does not reset the 10-unit CEL cost budget: cost and glob runtime state are shared across the complete ordered evaluation. Invalid expressions cannot be saved; runtime errors and budget exhaustion deny.

## Repository glob predicate

Use `glob(pattern, candidate)` in CEL to test a repository name. It returns a boolean for a **whole-name**, case-sensitive match; it never reads the filesystem or invokes a shell. For example:

```cel
resource_type == "repository" && glob("team/**/{app,{api,worker}}", resource_name)
```

Names are non-empty, relative, slash-separated paths. Empty, absolute, trailing-slash, repeated-slash, `.` and `..` path components do not match. Names must be valid UTF-8 and contain at most 255 Unicode scalar values. Patterns are at most 512 UTF-8 bytes; empty, absolute, repeated-slash, and trailing-slash patterns are invalid.

| Syntax | Meaning |
| --- | --- |
| `*` | Zero or more Unicode scalar values in one component; never `/` |
| `?` | Exactly one Unicode scalar value other than `/` |
| `[abc]`, `[a-z]` | One listed scalar or an inclusive ascending range |
| `[!abc]` | One scalar not listed; `!` is the only class-negation marker |
| `\x` | The next Unicode scalar is literal, including glob metacharacters |
| `**` | Recursive wildcard only as an entire path component; matches zero or more components |
| `{a,b}` | Either alternative; braces may nest |

Character classes compare Unicode scalar values (not bytes or grapheme clusters), case-sensitively. Ranges are inclusive by scalar value; reversed ranges and ranges containing `/` are invalid. A hyphen is literal at the start or end of a class, or when escaped. Classes cannot be empty or contain `/`. A trailing backslash, unmatched bracket/brace, or single-choice brace is invalid. `/` is always a path separator and cannot be escaped.

A component beginning with `.` matches only when the corresponding pattern component begins with an explicit literal dot (escaped `\.` also counts). `*`, `?`, classes, and `**` do not implicitly match leading-dot components. Globstar does not traverse such a component. No path normalization is performed.

Brace alternatives are limited to four nested levels and 32 fully expanded patterns; each brace needs at least two non-empty comma-separated choices. Numeric/alphabetic sequences such as `{1..3}` and extglob forms such as `@(a|b)` are unsupported. Dollar signs and backticks are ordinary literal characters: there is no variable substitution, command substitution, shell execution, or filesystem expansion. A pattern written dynamically in CEL is checked when evaluated; invalid dynamic patterns fail closed.

Glob matching is bounded to 50,000 matcher operations per call. The existing 10-unit CEL budget is shared across the entire ordered policy evaluation. A glob call costs at least one unit, otherwise `ceil((pattern scalar count + 1) × (candidate scalar count + 1) × expanded alternative count / 1,000)` units; ordinary CEL operations also consume that shared budget. Over-budget expressions, malformed patterns, and invalid candidate names cannot grant access. Save-time validation checks literal glob patterns, while the preview runs the same evaluator used by registry authorization, including dynamic patterns and runtime budget exhaustion.

Actions are explicit registry operations: `pull`, `push`, and `delete`. The effective account policy evaluates the user's ordered rules first, followed by each group's ordered rules in membership order. The first matching rule wins; its actions replace, rather than add to, any later grants. An empty action list explicitly denies access. Evaluation errors, including aggregate cost exhaustion across the complete ordered policy, deny without falling through to another rule or group.

Administrators manage group names, group rules, and each user's ordered memberships from the Groups page. Group and membership changes are persisted and affect the next registry authorization check for existing registry access tokens; they never expand the scope ceiling stored on an already-issued bearer.
