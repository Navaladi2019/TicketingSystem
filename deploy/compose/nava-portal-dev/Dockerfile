# The development stack's portal proxy and mail catcher (TICK-1536), for
# deploy/compose/compose.portal.yaml only. Build context is the repo root.
FROM public.ecr.aws/docker/library/golang:1.27.5-alpine@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY tools/dev/portalproxy ./tools/dev/portalproxy
COPY tools/dev/mailcatcher ./tools/dev/mailcatcher
RUN CGO_ENABLED=0 go build -trimpath -o /out/ ./tools/dev/portalproxy ./tools/dev/mailcatcher

FROM public.ecr.aws/docker/library/alpine:3.22.1@sha256:4bcff63911fcb4448bd4fdacec207030997caf25e9bea4045fa6c8c44de311d1
RUN adduser -D -u 10001 nava
COPY --from=build /out/ /usr/local/bin/
USER nava
