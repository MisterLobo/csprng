# Go Testing Skill

## Purpose

Run and interpret Go test suites with coverage analysis.

## Commands

### Run all tests with coverage

cd into the project dir first:
go test ./... -coverprofile=coverage.out

### View coverage summary

go tool cover -func=coverage.out

### View coverage as HTML (open in browser)

go tool cover -html=coverage.out

### Run tests with verbose output

go test -v ./...

### Run tests with race detector

go test -race ./...

### Run tests matching a pattern

go test -v -run "TestMyFunc" ./...

### Run tests with gotestsum (if installed)

gotestsum -- -coverprofile=coverage.out ./...

## Coverage gate

- Minimum 60% for internal/ packages
- cmd/ packages exempt (require integration tests)
- Review coverage.out — if internal/ drops below 60%, fail the build

## Output interpretation

- "coverage: 0.0%" — no tests
- "coverage: 100.0%" — fully covered
- "total: (statements) 42.5%" — overall coverage

## Tips

- Run from the Go module root (where go.mod lives)
- coverage.out can be deleted after review
- Use -count=1 to disable test caching
