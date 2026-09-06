# Secret Scanning Skill

## Purpose

Detect secrets, credentials, and sensitive data in code before committing.

## Tools

### trufflehog (recommended)

Find secrets in code:
trufflehog filesystem .

Scan a directory:
trufflehog filesystem ./path/to/code

### gitleaks (alternative)

Scan repo:
gitleaks detect --source . --verbose

### detect-secrets (pre-commit)

Install pre-commit hook:
detect-secrets install --pre-commit-hook

Scan for secrets:
detect-secrets scan > .secrets.baseline

### grep patterns (quick check)

grep -r "password\s*=" --include="*.go" --include="_.yaml" --include="_.json" .
grep -r "api_key\s*=" --include="*.go" .
grep -r "secret\s*=" --include="*.go" .

## Patterns that MUST be flagged

- AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY
- private_key, PRIVATE_KEY
- password=, passwd=, pwd=
- api_key=, API_KEY=
- bearer_token, Authorization: Bearer
- connection_string, DATABASE_URL
- Stripe keys (sk*live*, pk*live*)
- JWT tokens (eyJ...)
- Private keys (-----BEGIN PRIVATE KEY-----)
- Generic secret= patterns

## What to do if found

1. NEVER commit the secret
2. Remove the secret from the file
3. Rotate the secret if it was exposed
4. Use environment variables or secret manager instead

## Prevention

- Add sensitive patterns to .gitignore before committing
- Use OpenBao or env vars for secrets
- Pre-commit hooks should run secret scan before allowing commit
