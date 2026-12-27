.PHONY: check test

check: test
	go vet ./...
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }

test:
	go test ./...
