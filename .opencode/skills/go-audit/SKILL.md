# Go Security Audit Skill

## Purpose

Run gosec to audit Go code for security vulnerabilities.

## Tool

gosec — Go Security Checker

## Installation

go install github.com/securego/gosec/v2/cmd/gosec@latest

## Commands

### Run gosec on entire project

gosec ./...

### Run with specific severity only

gosec -severity=high,critical ./...

### Run with specific confidence only

gosec -confidence=high,medium ./...

### Output formats

gosec -fmt json -out results.json ./...
gosec -fmt sonarqube -out sonar.json ./...
gosec -fmt text ./... # default

### Skip certain tests

gosec -exclude=G104 ./... # skip nosec annotations

## Severity levels

- critical
- high
- medium
- low

## Common findings

| Rule | Description                 | Severity |
| ---- | --------------------------- | -------- |
| G101 | Hardcoded credentials       | high     |
| G102 | Bind to all interfaces      | high     |
| G103 | Use of unsafe package       | medium   |
| G104 | Errors not checked          | low      |
| G106 | TLS config issues           | high     |
| G204 | Command injection           | critical |
| G304 | File access with user input | critical |
| G401 | weak crypto (md5/sha1)      | medium   |
| G502 | weak TLS (SSLv2/SSLv3)      | high     |
| G601 | Implicit memory aliasing    | low      |

## Integration with CI

gosec -fmt json -out gosec-results.json ./...

# Then upload to security dashboard

## Tips

- Run from the Go module root
- Review findings carefully — not all apply to your context
- Some rules may need explicit exclusions for intentional patterns
