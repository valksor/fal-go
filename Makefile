.PHONY: quality ci-quality test ci-test test-race test-cover vuln fmt vet lint alias tidy deps ci help

GO ?= go

# Default target
all: ci

# ──────────────────────────────────────────────────────────────────────────────
# Quality & Testing
# ──────────────────────────────────────────────────────────────────────────────

## Format, vet, alias-check and lint (with autofix)
quality: fmt vet alias
	golangci-lint run ./... --fix

## Apply gofmt, goimports and gofumpt
fmt:
	$(GO) fmt ./...
	@command -v goimports >/dev/null && find . -name '*.go' -not -path './.claude/*' -exec goimports -w {} + || true
	@command -v gofumpt >/dev/null && find . -name '*.go' -not -path './.claude/*' -exec gofumpt -extra -w {} + || true

## go vet
vet:
	$(GO) vet ./...

## Flag unnecessary import aliases (requires gawk)
alias:
	@alias_issues="$$(./.github/alias.sh || true)"; \
	if [ -n "$$alias_issues" ]; then \
		echo "Unnecessary import alias detected:"; \
		echo "$$alias_issues"; \
		exit 1; \
	fi

## golangci-lint (no autofix)
lint:
	golangci-lint run ./...

## CI quality checks (no autofix — fail on any finding)
ci-quality:
	$(GO) fmt ./...
	@command -v goimports >/dev/null && find . -name '*.go' -not -path './.claude/*' -exec goimports -w {} + || true
	@command -v gofumpt >/dev/null && find . -name '*.go' -not -path './.claude/*' -exec gofumpt -extra -w {} + || true
	$(GO) vet ./...
	@alias_issues="$$(./.github/alias.sh || true)"; \
	if [ -n "$$alias_issues" ]; then \
		echo "Unnecessary import alias detected:"; \
		echo "$$alias_issues"; \
		exit 1; \
	fi
	golangci-lint run ./...

## Run all tests
test:
	$(GO) test ./...

## CI tests
ci-test:
	$(GO) test ./...

## Run tests with the race detector
test-race:
	$(GO) test -race ./...

## Coverage report (coverage.html)
test-cover:
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -html=coverage.out -o coverage.html

## Vulnerability scan
vuln:
	govulncheck ./...

## Tidy the module
tidy:
	$(GO) mod tidy

## Download dependencies
deps:
	$(GO) mod download

## CI: quality + tests + compile check
ci: ci-quality ci-test
	$(GO) build ./...

## Show available targets
help:
	@echo "Quality & Testing:"
	@echo "  make quality      Format, vet, alias-check, lint (with autofix)"
	@echo "  make fmt          Apply gofmt + goimports + gofumpt"
	@echo "  make lint         golangci-lint (no autofix)"
	@echo "  make test         Run all tests"
	@echo "  make test-race    Run tests with the race detector"
	@echo "  make test-cover   Coverage report (coverage.html)"
	@echo "  make vuln         Vulnerability scan (govulncheck)"
	@echo ""
	@echo "CI:"
	@echo "  make ci           ci-quality + ci-test + build"
	@echo ""
	@echo "Modules:"
	@echo "  make tidy         go mod tidy"
	@echo "  make deps         go mod download"
