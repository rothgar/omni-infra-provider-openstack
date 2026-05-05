BINARY := omni-infra-provider-openstack
IMAGE := ghcr.io/rothgar/$(BINARY)
TAG ?= latest

.PHONY: build
build:
	CGO_ENABLED=0 go build -o $(BINARY) ./cmd/$(BINARY)

.PHONY: docker-build
docker-build:
	docker build -t $(IMAGE):$(TAG) .

.PHONY: run
run: docker-build
	docker run --rm --env-file .env $(IMAGE):$(TAG) --os-insecure

.PHONY: test
test:
	CGO_ENABLED=0 go test ./... -count=1

.PHONY: clean
clean:
	rm -f $(BINARY)
