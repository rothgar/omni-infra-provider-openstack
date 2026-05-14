BINARY := omni-infra-provider-openstack
IMAGE := ghcr.io/rothgar/$(BINARY)
TAG ?= latest

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-15s %s\n", $$1, $$2}'

.PHONY: build
build: ## Build the binary
	CGO_ENABLED=0 go build -o $(BINARY) ./cmd/$(BINARY)

.PHONY: docker-build
docker-build: ## Build the Docker image
	docker build -t $(IMAGE):$(TAG) .

.PHONY: run
run: docker-build ## Build and run the provider with .env credentials
	docker run --rm --env-file .env $(IMAGE):$(TAG) --os-insecure

.PHONY: test
test: ## Run all tests
	CGO_ENABLED=0 go test ./... -count=1

.PHONY: clean
clean: ## Remove built binary
	rm -f $(BINARY)
