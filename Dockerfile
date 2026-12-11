# syntax=docker/dockerfile:1

# Build the web UI (Svelte) into internal/web/dist, which the binary embeds.
FROM node:22-alpine AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci
COPY ui/ ./
COPY internal/web/dist/.gitignore /src/internal/web/dist/.gitignore
RUN npm run build

# Build a static binary (pure-Go SQLite, so no cgo is needed).
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/internal/web/dist/ internal/web/dist/
# Shown by `civic version` and on the Status page. .git is not copied into
# the build, so pass it in: --build-arg CIVIC_VERSION=$(git describe --always --dirty)
ARG CIVIC_VERSION=dev
RUN CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags="-s -w -X main.version=${CIVIC_VERSION}" -o /out/civic ./cmd/civic \
 && mkdir -p /out/data

# Minimal runtime: CA certificates and tzdata, no shell, non-root user (uid 65532).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/civic /usr/local/bin/civic
# The database and the raw page store live in /data. It is owned by the
# runtime user so a fresh named volume mounted there is writable.
COPY --from=build --chown=nonroot:nonroot /out/data /data
ENV CIVIC_DATA=/data
# `civic serve` listens on all interfaces inside the container.
ENV CIVIC_ADDR=:8080
EXPOSE 8080
VOLUME ["/data"]
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/civic"]
CMD ["help"]
