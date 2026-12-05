# syntax=docker/dockerfile:1.7
# Build context is the repository root:  docker build -f services/hrms-operations/Dockerfile .
ARG GO_VERSION=1.26

FROM golang:${GO_VERSION}-alpine AS build
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /src
COPY shared/ shared/
COPY services/hrms-operations/ services/hrms-operations/
WORKDIR /src/services/hrms-operations
RUN --mount=type=cache,target=/go/pkg/mod go mod download
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build     CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=build /out/server /app/server
USER nonroot:nonroot
EXPOSE 8086
ENTRYPOINT ["/app/server"]
