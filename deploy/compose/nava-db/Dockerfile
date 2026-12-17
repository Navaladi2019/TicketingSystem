# Build context is the repo root (see compose.yaml). One image for the two
# one-shot database jobs: `nava-db roles` (db-roles) and `nava-db migrate`.
FROM public.ecr.aws/docker/library/golang:1.27.5-alpine@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY db ./db
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/nava-db ./cmd/nava-db

FROM public.ecr.aws/docker/library/alpine:3.22.1@sha256:4bcff63911fcb4448bd4fdacec207030997caf25e9bea4045fa6c8c44de311d1
RUN adduser -D -u 10001 nava
COPY --from=build /out/nava-db /usr/local/bin/nava-db
USER nava
ENTRYPOINT ["/usr/local/bin/nava-db"]
