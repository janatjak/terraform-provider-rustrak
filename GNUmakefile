SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c

# Rustrak's OpenAPI document (AGPL-3.0-only) is never committed: it is
# downloaded from the pinned URL, verified and stripped of prose before code
# generation.
SPEC_URL    := $(shell cat api/openapi.url)
SPEC_SHA256 := $(shell cat api/openapi.sha256)
CACHE       := .cache

# Acceptance tests run against docker-compose.test.yml.
RUSTRAK_VERSION ?= v0.40.1
RUSTRAK_PORT    ?= 18080
export RUSTRAK_ENDPOINT ?= http://localhost:$(RUSTRAK_PORT)
export RUSTRAK_TOKEN    ?= 0123456789abcdef0123456789abcdef01234567
export RUSTRAK_ACC_OWNER ?= owner@example.com:acceptance-tests-only-owner-password

TOFU      ?= $(shell command -v tofu)
TERRAFORM ?= $(shell command -v terraform)

# Unit tests also start a provider through a CLI; OpenTofu is the default.
export TF_ACC_TERRAFORM_PATH     ?= $(TOFU)
export TF_ACC_PROVIDER_HOST      ?= registry.opentofu.org
export TF_ACC_PROVIDER_NAMESPACE ?= janatjak

COMPOSE := docker compose -f docker-compose.test.yml

default: fmt lint build test

build:
	go build -v ./...

install:
	go install -v .

lint:
	golangci-lint run
	cd tools && golangci-lint run --config ../.golangci.yml ./...

fmt:
	golangci-lint fmt
	cd tools && golangci-lint fmt --config ../.golangci.yml
	$(TOFU) fmt -recursive examples/

test:
	go test -cover -timeout=5m -parallel=10 ./...

# Regenerates everything derived: the API client and the docs.
generate: api-generate docs

$(CACHE)/openapi.json: api/openapi.url api/openapi.sha256
	@mkdir -p $(CACHE)
	curl -fsSL "$(SPEC_URL)" -o $@.tmp
	echo "$(SPEC_SHA256)  $@.tmp" | shasum -a 256 -c - >/dev/null
	mv $@.tmp $@

$(CACHE)/openapi.stripped.json: $(CACHE)/openapi.json tools/specstrip/main.go
	cd tools && go run ./specstrip ../$< ../$@

api-generate: $(CACHE)/openapi.stripped.json
	go tool -modfile=tools/go.mod oapi-codegen -config api/oapi-codegen.yaml $<

docs:
	./scripts/docs.sh

# Pin a new Rustrak release: make api-pin RUSTRAK_TAG=v0.40.1
api-pin:
	@test -n "$(RUSTRAK_TAG)" || { echo "usage: make api-pin RUSTRAK_TAG=vX.Y.Z"; exit 2; }
	echo "https://raw.githubusercontent.com/rustrak/rustrak/$(RUSTRAK_TAG)/apps/server/openapi.json" > api/openapi.url
	curl -fsSL "$$(cat api/openapi.url)" | shasum -a 256 | cut -d' ' -f1 > api/openapi.sha256
	rm -f $(CACHE)/openapi.json $(CACHE)/openapi.stripped.json
	$(MAKE) api-generate

# Compares the pinned spec with the latest Rustrak release; fails on change.
api-diff: $(CACHE)/openapi.stripped.json
	./scripts/api-diff.sh $<

rustrak-up:
	RUSTRAK_VERSION=$(RUSTRAK_VERSION) RUSTRAK_PORT=$(RUSTRAK_PORT) $(COMPOSE) up -d --pull missing
	@for i in $$(seq 1 90); do \
	  curl -fsS "$(RUSTRAK_ENDPOINT)/health/ready" >/dev/null 2>&1 && { echo "Rustrak is ready at $(RUSTRAK_ENDPOINT)"; exit 0; }; \
	  sleep 1; \
	done; \
	$(COMPOSE) logs; echo "Rustrak did not become ready"; exit 1

rustrak-down:
	$(COMPOSE) down -v

testacc: testacc-tofu

# Acceptance runs use -count=1: their results depend on the Rustrak under
# test, which go test's cache does not see, so a cached pass could hide a
# failure against another version.
testacc-tofu:
	TF_ACC=1 TF_ACC_TERRAFORM_PATH="$(TOFU)" TF_ACC_PROVIDER_HOST=registry.opentofu.org \
	  go test -v -count=1 -cover -timeout 120m ./...

testacc-terraform:
	TF_ACC=1 TF_ACC_TERRAFORM_PATH="$(TERRAFORM)" TF_ACC_PROVIDER_HOST=registry.terraform.io \
	  go test -v -count=1 -cover -timeout 120m ./...

.PHONY: default build install lint fmt test generate api-generate docs api-pin api-diff \
	rustrak-up rustrak-down testacc testacc-tofu testacc-terraform
