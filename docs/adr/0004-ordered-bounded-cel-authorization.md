# Use ordered, bounded CEL authorization

Accepted design, recorded 2026-12-10. Use CEL conditions with explicit action
grants, evaluating user rules first and then groups in explicit membership
order. The first matching rule supplies the entire grant, including an empty
grant that denies. Matching rules are not unioned; no match, evaluation errors,
and exhausted budgets deny. Ordered exceptions are intentional, so replacing
this model with additive roles or permissive error fallthrough would change
the security contract.

PAT restrictions either inherit current account permissions or narrow them
through ordered rules. Effective bearer authority is bounded by issued
grants, current account authority, and current PAT restrictions. Expanding
policy never expands an already-issued bearer. Administrative authority does
not imply content pull/push/delete permission; anonymous pulls require policy,
catalog discovery is separately authorized, and anonymous writes are denied.
Ordinary account administration must preserve at least one enabled administrator.

Previews and live authorization share one bounded evaluator. Its environment
excludes secrets, arbitrary I/O, and mutable image metadata. The glob predicate
is pure string matching with an explicit grammar, not shell execution or
filesystem expansion. Errors from an evaluated glob must deny the policy even
when CEL boolean logic could otherwise mask them.

The [authorization guide](../authorization-rules.md) owns exact variables,
grammar, ordering, and resource limits. [ADR 0001](0001-database-backed-registry-access-tokens.md)
owns live bearer verification.
