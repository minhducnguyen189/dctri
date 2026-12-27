# syntax=docker/dockerfile:1
# dctri: Go server with the Angular UI embedded, plus a pinned Trivy binary.
# Build: docker build --build-arg VERSION=0.1.0 -t dctri .   (podman build works the same)

# --- 1. Angular UI -----------------------------------------------------------
FROM --platform=$BUILDPLATFORM docker.io/library/node:24-bookworm-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npx ng build --configuration production

# --- 2. Go binary (CGO-free, cross-compiled for the target platform) ----------
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS go
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/web/dist/web/browser/ internal/web/dist/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath \
      -ldflags "-s -w -X github.com/minhducnguyen189/dctri/internal/version.Version=${VERSION}" \
      -o /out/dctri ./cmd/dctri

# --- 3. Pinned Trivy ----------------------------------------------------------
FROM docker.io/aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36 AS trivy

# --- 4. Runtime ---------------------------------------------------------------
# Runs as root so the mounted Docker/Podman socket is readable on Docker,
# rootful Podman and rootless Podman (where container root is the host user).
FROM gcr.io/distroless/static-debian12@sha256:d75cdd72874d4790092fcb1b058493ecf6bb5bf2b2b897045b00ff01d91843f2
COPY --from=go /out/dctri /usr/local/bin/dctri
COPY --from=trivy /usr/local/bin/trivy /usr/local/bin/trivy
ENV DCTRI_ADDR=:8080 \
    DCTRI_DATA_DIR=/data \
    TRIVY_CACHE_DIR=/cache/trivy \
    DCTRI_RUNTIME_SOCKET=/var/run/docker.sock
VOLUME ["/data", "/cache/trivy"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/usr/local/bin/dctri", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/dctri"]
CMD ["serve"]
