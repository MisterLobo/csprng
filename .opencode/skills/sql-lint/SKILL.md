# SQL Lint Skill

## Purpose

Format and lint SQL migration files.

## Tools

### sqlfluff (recommended)

Install:
pip install sqlfluff

Lint a file:
sqlfluff lint migrations/000042_add_email.up.sql

Fix auto-fixable issues:
sqlfluff fix migrations/000042_add_email.up.sql

### pgformatter

Install:
pip install pgformatter

Format SQL:
pg_format -i input.sql -o output.sql

### golang-migrate lint (for migration files)

migrate lint -path migrations/

## Migration file naming

Format: <version>\_<description>.up.sql
Example: 000042_add_email.up.sql

## Version formats

- Sequential: 000001, 000002
- Timestamp: 20260906120000
- Date-based: 2026_09_06_120000

## SQL style rules

- Use snake_case for column/table names
- Use UPPER for keywords: SELECT, FROM, WHERE
- Indent with 2 spaces
- Use single quotes for strings
- Always specify columns in INSERT
- Use explicit JOINs over implicit (comma-separated)
- Add spaces around operators

## Migration rules

- Every migration needs UP and DOWN
- UP: apply changes
- DOWN: rollback changes
- Use IF EXISTS / IF NOT EXISTS for safety
- Never DROP columns without DOWN migration
- Keep migrations small and focused

## Pre-commit hook

Add to .pre-commit-config.yaml:

```yaml
repos:
  - repo: https://github.com/sqlfluff/sqlfluff
    rev: 2.0.0
    hooks:
      - id: sqlfluff-lint
        files: migrations/.*\.sql$
```
