# Build context is the repo root (see compose.yaml).
# ADR-016 D11 (TICK-1498): the operator web app's vite build, embedded into nava-onboard below. The
# same Node image and root lockfile as nava-core's; npm ci needs every workspace's manifest.
FROM public.ecr.aws/docker/library/node:22.12.0-alpine@sha256:51eff88af6dff26f59316b6e356188ffa2c422bd3c3b76f2556a2e7e89d080bd AS operator-console
WORKDIR /src
COPY package.json package-lock.json ./
COPY sdk/ts/package.json ./sdk/ts/
COPY widget/package.json ./widget/
COPY ui/package.json ./ui/
COPY forms-core/package.json ./forms-core/
COPY tokens/package.json ./tokens/
COPY console/package.json ./console/
COPY operator-console/package.json ./operator-console/
# The app builds from @nava/ui's source and the tokens (TICK-1499), as the console does.
RUN npm ci --workspace @nava/ui --workspace @nava/operator-console
COPY ui ./ui
COPY tokens ./tokens
COPY operator-console ./operator-console
RUN npm run build -w @nava/operator-console

FROM public.ecr.aws/docker/library/golang:1.27.5-alpine@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY api ./api
COPY --from=operator-console /src/operator-console/dist/ ./internal/consolebundle/operatorbundle/assets/
RUN grep -q 'property="csp-nonce"' internal/consolebundle/operatorbundle/assets/index.html
RUN CGO_ENABLED=0 go build -trimpath -o /out/nava-onboard ./cmd/nava-onboard

FROM public.ecr.aws/docker/library/alpine:3.22.1@sha256:4bcff63911fcb4448bd4fdacec207030997caf25e9bea4045fa6c8c44de311d1
RUN adduser -D -u 10001 nava
COPY --from=build /out/nava-onboard /usr/local/bin/nava-onboard
USER nava
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/nava-onboard"]
