.PHONY: test vet proto

test:
	go test ./... -coverprofile=coverage.out

vet:
	go vet ./...

# proto: regenerate Go stubs from the shared repo-root contracts (proto/).
# Requires buf + protoc-gen-go + protoc-gen-go-grpc on PATH.
# Output internal/grpc/pb/ is per-runtime-local and gitignored (TKT-058).
proto:
	buf generate --template buf.gen.yaml
