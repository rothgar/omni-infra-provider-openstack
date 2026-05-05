FROM --platform=${BUILDPLATFORM} golang:1.24 AS builder

ARG TARGETOS TARGETARCH
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go test ./...
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -o /omni-infra-provider-openstack ./cmd/omni-infra-provider-openstack

FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /omni-infra-provider-openstack /omni-infra-provider-openstack
ENTRYPOINT ["/omni-infra-provider-openstack"]
