.PHONY: web build test lint run-studio run-hosting image push-image

# Build the React app into web/dist (embedded into the Go binary). The Vite build empties the
# folder, so recreate the placeholder that keeps fresh clones compiling.
web:
	cd web && pnpm install --frozen-lockfile && pnpm run build
	touch web/dist/.gitkeep

build: web
	CGO_ENABLED=0 go build -trimpath -o bin/audiobook ./cmd/audiobook

test:
	go vet ./...
	go test -race ./...
	cd web && pnpm test

lint:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	cd web && pnpm run lint

run-studio: build
	./bin/audiobook --mode studio

run-hosting: build
	./bin/audiobook --mode hosting --addr 127.0.0.1:8080

# Hosting image for the Oracle VPS (arm64). Needs `podman login ghcr.io` for push-image. See deploy/DEPLOY.md.
IMAGE ?= ghcr.io/safari3308/audiobook
TAG ?= $(shell git rev-parse --short HEAD)
image:
	podman build --platform linux/arm64 --build-arg VERSION=$(TAG) -f deploy/Dockerfile -t $(IMAGE):$(TAG) -t $(IMAGE):latest .

# Refuses to publish a build of uncommitted changes.
push-image:
	@test -z "$$(git status --porcelain)" || (echo "working tree is not clean; commit first" && exit 1)
	$(MAKE) image
	podman push $(IMAGE):$(TAG)
	podman push $(IMAGE):latest
