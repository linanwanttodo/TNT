VERSION ?= 0.0.7-dev
LDFLAGS := -X github.com/linanwanttodo/tnt/internal/version.Version=$(VERSION)

.PHONY: build run test vet fmt lint clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/tnt ./cmd/tnt

run:
	go run -ldflags "$(LDFLAGS)" ./cmd/tnt $(ARGS)

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

lint: vet
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

clean:
	rm -rf bin
