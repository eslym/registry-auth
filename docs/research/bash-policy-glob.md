# Bash-inspired repository glob policy

Historical research, superseded by the implemented [authorization rule and glob contract](../authorization-rules.md). In particular, the selected contract includes bounded nested brace alternatives, unlike the original proposal below. Use [ADR 0004](../adr/0004-ordered-bounded-cel-authorization.md) for the decision.

**Scope:** Translate “use bash standard” for CEL `glob(pattern, repositoryName)` into a deterministic string-matching policy. This is not a shell and must not expand against the host filesystem or execute commands.

## What Bash documents

Bash filename expansion is more than matching: after word splitting it expands unquoted `*`, `?`, and `[` patterns against filenames, sorts the results, and handles unmatched patterns according to `nullglob`/`failglob` (default: leave the word unchanged). Filename expansion requires explicit `/` matching, and leading `.` at a path component is excluded unless explicitly matched or `dotglob` is enabled. `nocaseglob` changes case behavior. These are shell/filesystem semantics, not portable string-predicate semantics. [GNU Bash manual: Filename Expansion](https://www.gnu.org/software/bash/manual/html_node/Filename-Expansion.html)

Bash pattern matching uses `*`, `?`, bracket expressions, and (when `extglob` is enabled) `?(pattern-list)`, `*(...)`, `+(...)`, `@(...)`, and `!(...)`. For filename matching, `/` must be matched explicitly; outside filename matching, a special pattern can match `/`. `globstar` makes `**` match files and directories recursively; when followed by `/`, it matches directories and their contents. [GNU Bash manual: Pattern Matching](https://www.gnu.org/software/bash/manual/html_node/Pattern-Matching.html) · [GNU Bash manual: `shopt`](https://www.gnu.org/software/bash/manual/html_node/The-Shopt-Builtin.html)

Brace expansion is a separate, strictly textual shell expansion, happens before other expansions, and produces strings whether or not files exist. It is not filename globbing and should not be silently included in a glob predicate. [GNU Bash manual: Brace Expansion](https://www.gnu.org/software/bash/manual/html_node/Brace-Expansion.html)

## Proposed safe profile

Treat `repositoryName` as a slash-separated logical path and return one boolean. Do not touch the filesystem, enumerate matches, perform shell expansion/word splitting/quoting, or interpret environment variables.

- Match the entire candidate string; `*` matches zero or more non-`/` characters, `?` one non-`/` character, and bracket expressions one character. Require `/` to be literal in the pattern.
- Support `**` only as a complete path component, with Bash `globstar` intent: it may match zero or more path components. Thus `team/**/image` matches both `team/image` and deeper paths. Do not make embedded `a**b` recursive.
- Exclude leading-dot path components unless the pattern's corresponding component begins with `.`. This applies at the beginning and after `/`, following Bash filename-expansion behavior.
- Use case-sensitive matching. Do not implement `nocaseglob`, `dotglob`, `GLOBIGNORE`, sorting, unmatched-pattern handling, or brace expansion: they are shell options/expansion mechanics, not intrinsic to a boolean CEL function.
- Reject malformed patterns with a CEL evaluation error, rather than Bash's context-sensitive fallback/unchanged-word behavior. Bound pattern length and matching work to avoid pathological CPU use.
- Leave extglob out of the initial profile unless explicitly required; it is an option-controlled Bash extension and can substantially complicate parsing and complexity guarantees.

This is a proposed explicit subset, not a claim of complete Bash compatibility.

## Decisions not implied by “Bash standard”

The phrase does not specify whether the desired operation is filename expansion or pattern matching, whether `globstar`/`extglob` are enabled, whether dotfiles and case are included, or which shell options affect no-match and sorting. It also does not define path normalization, empty strings, absolute paths, repeated `/`, malformed-pattern errors, resource limits, or CEL error behavior. Resolve these as policy/API decisions before implementation.

## Go matcher candidate (research only)

[`github.com/bmatcuk/doublestar/v4`](https://pkg.go.dev/github.com/bmatcuk/doublestar/v4) provides pure `Match` alongside filesystem-oriented `Glob`; its documentation describes Bash-inspired `**` and requires it as a path component. It is a plausible implementation candidate for the recursive path portion, but its exact syntax, dotfile behavior, error semantics, and resource bounds must be checked against the proposed profile before adoption. Do not use filesystem `Glob` for this CEL predicate.
