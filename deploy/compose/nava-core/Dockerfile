# Build context is the repo root (see compose.yaml).
# TICK-837 (ADR-007 D7): the widget's CDN build, embedded into nava-core below. The Node
# version is widget/.nvmrc. The build fails here when the widget does not build or the
# CDN output is not one file (CI-E13, npm run check:chunks).
FROM node:22.12.0-alpine AS widget
WORKDIR /src
COPY sdk/ts ./sdk/ts
COPY widget ./widget
RUN cd sdk/ts && npm ci && npm run build
RUN cd widget && npm ci && npm run build && npm run check:chunks

FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY api ./api
COPY --from=widget /src/widget/dist/cdn/ ./internal/embedbundle/assets/
RUN ls internal/embedbundle/assets/nava-records.*.js
RUN CGO_ENABLED=0 go build -trimpath -o /out/nava-core ./cmd/nava-core

FROM alpine:3.22.1
RUN adduser -D -u 10001 nava
COPY --from=build /out/nava-core /usr/local/bin/nava-core
USER nava
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/nava-core"]
