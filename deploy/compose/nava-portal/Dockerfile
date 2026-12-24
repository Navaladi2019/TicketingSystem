# Build context is the repo root (see compose.yaml).
# TICK-1538 (ADR-017 D6): the support page's vite build, embedded into nava-portal. Node is widget/.nvmrc.
FROM public.ecr.aws/docker/library/node:22.12.0-alpine@sha256:51eff88af6dff26f59316b6e356188ffa2c422bd3c3b76f2556a2e7e89d080bd AS page
WORKDIR /src
COPY package.json package-lock.json ./
COPY sdk/ts/package.json ./sdk/ts/
COPY ui/package.json ./ui/
COPY forms-core/package.json ./forms-core/
COPY tokens/package.json ./tokens/
COPY portal/package.json ./portal/
RUN npm ci --workspace @nava/sdk --workspace @nava/ui --workspace @nava/forms-core --workspace @nava/tokens --workspace @nava/portal
COPY sdk/ts ./sdk/ts
COPY ui ./ui
COPY forms-core ./forms-core
COPY tokens ./tokens
COPY portal ./portal
COPY console/src/assets/fonts ./console/src/assets/fonts
RUN cd sdk/ts && npm run build && cd /src/portal && npm run build
FROM public.ecr.aws/docker/library/golang:1.27.5-alpine@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY api ./api
COPY --from=page /src/portal/dist/ ./internal/portalbundle/assets/
RUN grep -q 'property="csp-nonce"' internal/portalbundle/assets/index.html
RUN CGO_ENABLED=0 go build -trimpath -o /out/nava-portal ./cmd/nava-portal

FROM public.ecr.aws/docker/library/alpine:3.22.1@sha256:4bcff63911fcb4448bd4fdacec207030997caf25e9bea4045fa6c8c44de311d1
RUN adduser -D -u 10001 nava
COPY --from=build /out/nava-portal /usr/local/bin/nava-portal
USER nava
EXPOSE 8082
ENTRYPOINT ["/usr/local/bin/nava-portal"]
