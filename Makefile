.PHONY: all fmt vet hex golangci lint test demo
all: lint test demo

fmt:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

hex:
	scripts/check-hexagonal.sh

golangci:
	@if command -v golangci-lint >/dev/null; then golangci-lint run ./...; else echo "golangci-lint no instalado: se omite"; fi

lint: fmt vet hex golangci

# -short saltea la aceptación contra Postgres; corre en make demo.
test:
	go test -race -short -count=1 ./...

# Necesita DATABASE_URL apuntando a un Postgres descartable (se recrea el esquema de examples/shop).
demo:
	go build -o bin/planguard ./cmd/planguard
	scripts/demo.sh bin/planguard
