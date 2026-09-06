# Commit Message Skill

## Purpose

Write valid conventional commit messages that pass commitlint.

## Format

<type>(<scope>): <subject>

body (optional)

Refs: TKT-NNN

## Types

- feat: new feature
- fix: bug fix
- docs: documentation only
- style: formatting, no code change
- refactor: code change that neither fixes a bug nor adds a feature
- test: adding or updating tests
- chore: maintenance tasks (deps, config, build)
- perf: performance improvement
- ci: CI changes
- revert: revert a previous commit

## Rules

- subject: lowercase, no period, max 72 chars, imperative mood ("add" not "added")
- type must match one of: build, chore, ci, docs, feat, fix, perf, refactor, revert, style, test
- subject must not be sentence-case, start-case, pascal-case, or upper-case
- footer must have leading blank line if body is present
- footer "Refs:" must reference ticket number

## Common errors

- "subject may not be empty" — subject is missing
- "type must be one of [...]" — type is invalid
- "subject must not be sentence-case" — subject starts with capital or ends with period
- "footer must have leading blank line" — missing blank line before body/footer

## Validate before committing

echo "type(scope): subject" | npx commitlint

Or use commitlint CLI:
commitlint --edit
