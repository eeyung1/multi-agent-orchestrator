GO ?= go

.PHONY: check fmt vet test race lint cover build fuzz

fmt:
	$(GO) fmt ./...
	@files=$$(git ls-files '*.go' | xargs gofmt -l); \
	if [ -n "$$files" ]; then echo "unformatted:"; echo "$$files"; exit 1; fi

vet:
	$(GO) vet ./...

test:
	$(GO) test -count=1 ./...

race:
	$(GO) test -race -count=1 ./internal/state ./internal/scheduler ./internal/coordination ./internal/execution ./internal/agentregistry ./internal/agenttransport ./internal/agentattachment

cover:
	$(GO) test -count=1 -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1

lint:
	golangci-lint run

build:
	$(GO) build ./...

fuzz:
	$(GO) test -run '^$$' -fuzz FuzzDecode -fuzztime 30s ./internal/strictjson
	$(GO) test -run '^$$' -fuzz FuzzDecodeEnvelope -fuzztime 30s ./internal/agentprotocol

check: fmt vet test
