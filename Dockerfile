ARG BASE_IMAGE=golang:1.26
FROM ${BASE_IMAGE} AS builder
ARG TARGETOS
ARG TARGETARCH

WORKDIR /workspace
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# Pure Go, fonts and web UI are embedded: a static binary for distroless
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o qr-code-generator ./cmd

FROM gcr.io/distroless/static:nonroot
WORKDIR /
COPY --from=builder /workspace/qr-code-generator .
USER 65532:65532
EXPOSE 8080

ENTRYPOINT ["/qr-code-generator"]
CMD ["serve"]
