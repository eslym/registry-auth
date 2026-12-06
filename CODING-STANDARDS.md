# Coding standards

Apply these standards when implementing, refactoring, or reviewing the Go application.

## Laravel first

- Read the installed Laravel for Go version's documentation before choosing APIs. Use the relevant framework skill to locate it.
- Use framework features for validation, authorization, persistence, transactions, sessions, and responses rather than custom equivalents.
- Follow resource-oriented Laravel conventions, not generic Go service/repository layering.

## Request validation and control flow

- Validate request bodies and query input with Laravel's typed validation APIs and rules before using the input.
- Express required fields, formats, lengths, ranges, allowed values, and cross-field input constraints through validators, including custom rules where needed. Return framework validation errors to forms.
- Keep request validation out of hand-written `if/else` chains. Client-side checks supplement server validation; they never replace it.
- For request validation, use framework rules instead of hand-written `if/else` checks. Elsewhere, use `if/else`, switches, or guard clauses according to which makes the type-safe control flow clearest.
- Keep authorization in model abilities/policies and use framework authorization checks at request boundaries.
- Enforce state-dependent domain invariants inside the transaction that performs the mutation. Validators alone cannot protect against concurrent state changes.
- Ordinary Go error checks remain appropriate; framework validators are for input validation, not a replacement for error handling.

## Persistence and concurrency

- Use Laravel models, relationships, query builders, migrations, and transaction APIs for application persistence. Avoid raw SQL, including hand-written queries passed to execution methods.
- Use the schema builder for migrations.
- Preserve atomicity and concurrency guarantees when replacing SQL. Read-check-write sequences outside a suitable transaction are not an acceptable substitute for atomic safeguards.
- If the installed framework cannot express a required operation safely, identify the gap and discuss it before introducing a raw-SQL exception or custom persistence mechanism.

## Handlers and domain logic

- Organize handlers into cohesive domain packages, with related operations grouped in focused files (for example, authentication flows together in `handlers/auth` and user administration in `handlers/users`).
- Use standard actions such as `Index`, `Show`, `Store`, `Edit`, `Update`, and `Destroy` when they clearly describe the operation. In a domain package with several resources or flows, use descriptive operation names such as `StartLogin`, `Invite`, or `PreviewAuthorizationRules` to avoid collisions and communicate intent.
- Keep straightforward request orchestration and persistence in the resource handler. Do not add an `actions` function merely to move or forward the handler's implementation.
- Extract cohesive domain behavior only when it provides substantive shared logic or encapsulates a meaningful invariant or algorithm. A shared policy evaluator is meaningful; a one-line forwarding wrapper is not.
- Avoid speculative repositories, generic service layers, and input types that merely shuttle data through unnecessary layers.

## Verification

- Test observable application behavior through public HTTP/browser boundaries and approved domain seams rather than private helper structure.
- Cover validation errors, authorization denials, and security invariants, including concurrency where relevant.
- Run affected tests after changes and the full suite against the final integrated state before merging. Documentation-only changes require no runtime tests.
