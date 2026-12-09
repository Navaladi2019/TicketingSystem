# Build context is the repo root (see compose.yaml).
# TICK-837 (ADR-007 D7): the widget's CDN build, embedded into nava-core below. The Node
# version is widget/.nvmrc. The build fails here when the widget does not build or the
# CDN output is not one file (CI-E13, npm run check:chunks). One root lockfile (TICK-1373).
FROM node:22.12.0-alpine AS widget
WORKDIR /src
COPY package.json package-lock.json ./
COPY sdk/ts/package.json ./sdk/ts/
COPY widget/package.json ./widget/
COPY ui/package.json ./ui/
COPY forms-core/package.json ./forms-core/
COPY console/package.json ./console/
RUN npm ci --workspace @nava/sdk --workspace @nava/records-widget
COPY sdk/ts ./sdk/ts
COPY widget ./widget
RUN cd sdk/ts && npm run build && cd /src/widget && npm run build && npm run check:chunks

# TICK-1377 (ADR-013 D4): the console's vite build, embedded into nava-core below (console/dist
# holds index.html with the csp-nonce meta tag; the go build fails without it, consolebundle.Check).
FROM node:22.12.0-alpine AS console
WORKDIR /src
COPY package.json package-lock.json ./
COPY sdk/ts/package.json ./sdk/ts/
COPY widget/package.json ./widget/
COPY ui/package.json ./ui/
COPY forms-core/package.json ./forms-core/
COPY console/package.json ./console/
RUN npm ci --workspace @nava/console --workspace @nava/ui --workspace @nava/sdk
COPY sdk/ts ./sdk/ts
COPY ui ./ui
COPY console ./console
RUN cd console && npm run build

FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY api ./api
COPY --from=widget /src/widget/dist/cdn/ ./internal/embedbundle/assets/
COPY --from=console /src/console/dist/ ./internal/consolebundle/assets/
RUN grep -q 'property="csp-nonce"' internal/consolebundle/assets/index.html
RUN ls internal/embedbundle/assets/nava-records.*.js
RUN CGO_ENABLED=0 go build -trimpath -o /out/nava-core ./cmd/nava-core

FROM alpine:3.22.1
RUN adduser -D -u 10001 nava
COPY --from=build /out/nava-core /usr/local/bin/nava-core
USER nava
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/nava-core"]
