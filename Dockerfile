# Stage 1: browser client, generated from the published OpenAPI document.
FROM --platform=$BUILDPLATFORM node:26-trixie-slim AS web

WORKDIR /build/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY docs/api/openapi.json /build/docs/api/openapi.json
COPY internal/assets/manifest.json /build/internal/assets/manifest.json
COPY internal/core/job/data/jobs.json /build/internal/core/job/data/jobs.json
COPY web/ ./
RUN npm run build

# Stage 2: build
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /build

# Download dependencies before copying source to leverage Docker layer cache.
COPY go.mod go.sum ./
RUN go mod download

# Copy source and build a statically linked binary.
COPY . .
COPY --from=web /build/web/dist ./web/dist
RUN go run ./scripts/notices > /tmp/modules.txt && \
    cat "$(go env GOROOT)/LICENSE" /tmp/modules.txt > /THIRD_PARTY_NOTICES.txt
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -trimpath -ldflags="-s -w" -o /out/party2 ./cmd/party2

# Stage 3: minimal runtime image.
# distroless/static contains CA certificates and timezone data but no shell,
# no package manager, and no runtime toolchain.
FROM gcr.io/distroless/static-debian13:nonroot

COPY --from=builder /out/party2 /party2
COPY --from=builder /THIRD_PARTY_NOTICES.txt /

# Structured JSON logs go to stderr.
# The application reads PARTY2_DB_DSN from the environment.
EXPOSE 8080

ENTRYPOINT ["/party2"]
