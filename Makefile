VERSION ?= dev
IMAGE   ?= ghcr.io/minhducnguyen189/dctri:$(VERSION)
ENGINE  ?= $(shell command -v docker >/dev/null 2>&1 && echo docker || echo podman)
LDFLAGS := -s -w -X github.com/minhducnguyen189/dctri/internal/version.Version=$(VERSION)

.PHONY: all web build test test-go test-web lint run image smoke clean

all: build

## web: build the Angular app and copy it into internal/web/dist for embedding
web:
	cd web && npm ci && npx ng build --configuration production
	find internal/web/dist -mindepth 1 ! -name .gitkeep -delete
	cp -r web/dist/web/browser/. internal/web/dist/

## build: frontend + CGO-free Go binary at bin/dctri
build: web
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/dctri ./cmd/dctri

test: test-go test-web

test-go:
	go test ./...

test-web:
	cd web && npx ng test --watch=false

## lint: gofmt, go vet and staticcheck (version pinned by the tool directive in go.mod)
lint:
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...
	go tool staticcheck ./...

## run: local server with data under ./.data (Angular dev server: cd web && npx ng serve)
run:
	DCTRI_DATA_DIR=.data/data TRIVY_CACHE_DIR=.data/trivy go run ./cmd/dctri

image:
	$(ENGINE) build --build-arg VERSION=$(VERSION) -t $(IMAGE) .

smoke:
	scripts/smoke.sh $(ENGINE)
	scripts/smoke-self-update.sh $(ENGINE)

clean:
	find internal/web/dist -mindepth 1 ! -name .gitkeep -delete
	go clean
