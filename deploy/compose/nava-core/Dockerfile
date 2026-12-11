# Build context is the repo root (see compose.yaml).
# TICK-837, TICK-1377: the widget's CDN build and the console's vite build (ADR-013 D4), both embedded into
# nava-core below. Node is widget/.nvmrc; the widget must be one file (CI-E13). One root lockfile.
FROM node:22.12.0-alpine AS widget
WORKDIR /src
COPY package.json package-lock.json ./
COPY sdk/ts/package.json ./sdk/ts/
COPY widget/package.json ./widget/
COPY ui/package.json ./ui/
COPY forms-core/package.json ./forms-core/
COPY tokens/package.json ./tokens/
COPY console/package.json ./console/
RUN npm ci --workspace @nava/sdk --workspace @nava/records-widget --workspace @nava/ui --workspace @nava/console
COPY sdk/ts ./sdk/ts
COPY widget ./widget
COPY ui ./ui
COPY forms-core ./forms-core
COPY tokens ./tokens
COPY console ./console
RUN cd sdk/ts && npm run build && cd /src/widget && npm run build && npm run check:chunks && cd /src/console && npm run build
FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY api ./api
COPY --from=widget /src/widget/dist/cdn/ ./internal/embedbundle/assets/
COPY --from=widget /src/widget/dist/cdn-v2/ ./internal/embedbundle/assets/
COPY --from=widget /src/console/dist/ ./internal/consolebundle/assets/
RUN grep -q 'property="csp-nonce"' internal/consolebundle/assets/index.html
RUN ls internal/embedbundle/assets/nava-records.*.js
RUN ls internal/embedbundle/assets/nava-widget.*.js
RUN CGO_ENABLED=0 go build -trimpath -o /out/nava-core ./cmd/nava-core

FROM alpine:3.22.1
RUN adduser -D -u 10001 nava
COPY --from=build /out/nava-core /usr/local/bin/nava-core
USER nava
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/nava-core"]
