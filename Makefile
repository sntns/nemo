# Stamped into nemo, which then defaults its bundles' installer to the gill of
# that version: make build VERSION=0.1.0.
VERSION ?=
GILL ?= gill:dev
# The integration suites make runs, one after the other: the CI gives each one a job.
SUITES ?= e2e integration
GOTESTSUM := go run gotest.tools/gotestsum@v1.13.0 --format=testname

LDFLAGS := -s -w $(if $(VERSION),-X github.com/sntns/nemo/cli/version.stamped=$(VERSION))

.PHONY: all build install test integration unit-next integration-next lint gill gill-oci reference clean help

all: lint test build ## Lint, test and build

build: ## Build nemo into bin/
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/nemo ./cmd/nemo

install: ## Install nemo into GOBIN
	go install -trimpath -ldflags "$(LDFLAGS)" ./cmd/nemo

test: ## Run the tests
	$(GOTESTSUM) -- -race ./...

integration: ## Run the integration suites of SUITES, one after the other, on the Docker of DOCKER_HOST, a swarm manager: they create and remove objects there
	mkdir -p bin
	rm -f bin/e2e.cover
	@failed=0; for suite in $(SUITES); do \
		NEMO_E2E_COVERAGE=$(CURDIR)/bin/e2e.cover $(GOTESTSUM) -- -tags integration -count=1 -timeout 45m -coverpkg=./pkg/... -coverprofile=bin/$$suite.test.cover ./test/$$suite || failed=1; \
		[ ! -f bin/$$suite.test.cover ] || { echo "test/$$suite:" && go tool cover -func=bin/$$suite.test.cover | tail -1; }; \
	done; \
	[ ! -f bin/e2e.cover ] || { echo "nemo, end to end:" && go tool cover -func=bin/e2e.cover | tail -1; }; \
	exit $$failed

unit-next: ## Run the tests of next/ that need no Docker, on any system
	go test $(if $(filter Windows_NT,$(OS)),,-race) -count=1 ./next/...

integration-next: ## Run the integration tests of next/, which start their own Dockers on the Docker of this machine
	go test -tags integration -count=1 -timeout 20m ./next/...

lint: ## Run golangci-lint
	golangci-lint run ./...
	golangci-lint run -c next/.golangci.yml ./next/...

gill: ## Build gill's image into the local Docker, as $(GILL)
	docker build -f build/gill/Dockerfile -t $(GILL) .

gill-oci: ## Build gill as an OCI layout, for NEMO_INSTALLER=oci:$(CURDIR)/bin/gill.oci
	rm -rf bin/gill.oci
	docker buildx build -f build/gill/Dockerfile --provenance=false --output type=oci,dest=bin/gill.oci,tar=false .

reference: ## Write the reference of the commands into docs/reference/cli
	rm -rf docs/reference/cli && mkdir -p docs/reference/cli
	NEMO_INSTALLER= go run ./cmd/nemo reference docs/reference/cli

clean: ## Remove what the build wrote
	rm -rf bin dist

help: ## List the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'
