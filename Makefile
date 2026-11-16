IMG ?= ghcr.io/danielklt/qr-code-generator:latest
# The image name used in deploy/; build-installer replaces it with $(IMG)
BASE_IMG := ghcr.io/danielklt/qr-code-generator:latest

.PHONY: all
all: test build

.PHONY: fmt
fmt:
	gofmt -w cmd internal

.PHONY: lint
lint:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; echo "run 'make fmt'"; exit 1; }
	go vet ./...

.PHONY: test
test: lint
	go test ./... -race -coverprofile cover.out

.PHONY: build
build:
	CGO_ENABLED=0 go build -o bin/qr-code-generator ./cmd

## Web UI and API on http://localhost:8080
.PHONY: run
run:
	go run ./cmd serve

.PHONY: docker-build
docker-build:
	docker build -t $(IMG) .

## Render dist/install.yaml for $(IMG) (used by the release workflow and e2e)
.PHONY: build-installer
build-installer:
	mkdir -p dist
	kubectl kustomize deploy | sed 's#$(BASE_IMG)#$(IMG)#g' > dist/install.yaml

## End-to-end: build the image, deploy dist/install.yaml to a kind cluster, call the API
## through the NodePort Service. Needs docker, kind and kubectl.
KIND_CLUSTER ?= qr-e2e
E2E_IMG ?= ghcr.io/danielklt/qr-code-generator:e2e
.PHONY: test-e2e
test-e2e:
	hack/e2e.sh "$(KIND_CLUSTER)" "$(E2E_IMG)"
