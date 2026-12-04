# syntax=docker/dockerfile:1

# Build a static binary (pure-Go SQLite, so no cgo is needed).
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags="-s -w" -o /out/civic ./cmd/civic \
 && mkdir -p /out/data

# Minimal runtime: CA certificates and tzdata, no shell, non-root user (uid 65532).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/civic /usr/local/bin/civic
# The database and the raw page store live in /data. It is owned by the
# runtime user so a fresh named volume mounted there is writable.
COPY --from=build --chown=nonroot:nonroot /out/data /data
ENV CIVIC_DATA=/data
VOLUME ["/data"]
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/civic"]
CMD ["help"]
