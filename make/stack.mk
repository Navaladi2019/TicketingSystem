.PHONY: dev-secret-keys stack-mem buildkit-pull openobserve-pull prebuilt-pull prebuilt-publish ci-stack ci-stack-run stack-tests stack-main stack-internal-beside stack-internal stack-up stack-down stack-logs image image-ci ci-binaries smoke

# Builds the images, brings the stack up, runs every stack test, then tears
# it down (logs first on failure). The workflow runs `make stack-tests JOB=<job>`
# on each of its stack jobs.
# The tests are the files in deploy/compose/test/cases/, ordered and assigned to a CI job by the
# "# stack-case:" header of each (run-cases.sh); adding one needs no edit here or in ci.yml.
# healthy gates the rest. The read-only (parallel) cases then run at once under PARALLEL=1
# (TICK-153 O10), as ci-stack does; the CI steps set PARALLEL=1 too (TICK-628). The serial cases follow in
# order: dependencies stops Keycloak, trace counts every trace the Collector saw, idempotent
# restarts the stack, and dbroles changes roles. worker polls nava-tq, the queue the sdk
# suite's workers poll, so it sorts after that suite.
# JOB: a comma list of the cases' job= values (stack, stack-stories, stack-db,
# stack-internal), or all. The default is every case of the main stack.
# AREAS (TICK-563): the stack-case areas to run, all (the default: every case),
# none, or a comma list of keycloak, pgbouncer and db; a case whose area= is not
# listed prints "SKIP <case> (area <x> not touched)". CI sets it from
# `cichanged -areas`; a case without area= always runs.
JOB ?= stack,stack-stories,stack-db
stack-tests:
	@sh deploy/compose/test/run-cases.sh run $(JOB)
ci-stack: $(if $(IMAGE_CACHE),image-ci,image)
	@$(STACK_LOCK) $(MAKE) --no-print-directory ci-stack-run

# The main stack and its tests, and the internal overlay on a project of its
# own, after it or beside it (STACK_INTERNAL, TICK-153 O8).
# Each tears its project down; the main one prints its logs first on failure.
# The certificates come first: a bind mount of a missing file would make
# Docker create a directory in its place.
# This throwaway run, which ends in down -v, adds compose.ci.yaml, whose
# no-durability Postgres flags are now also in compose.yaml (TICK-166), so the
# dev project has them too; the overlay is kept as a duplicate.
ci-stack-run: export COMPOSE_FILE := compose.yaml:deploy/compose/compose.test.yaml:deploy/compose/compose.ci.yaml
ci-stack-run: dev-ca
	@$(MAKE) --no-print-directory $(if $(filter after,$(STACK_INTERNAL)),-j1,-j 2) stack-main stack-internal-beside

stack-main:
	@status=0; $(MAKE) --no-print-directory -j1 stack-up stack-tests PARALLEL=1 || status=$$?; if [ $$status -ne 0 ]; then $(MAKE) --no-print-directory stack-logs; fi; $(MAKE) --no-print-directory stack-down; exit $$status

# The internal overlay needs a fresh stack. Host ports 0: Docker picks free
# ones, so it cannot collide with the main stack's.
INTERNAL_PROJECT = $(COMPOSE_PROJECT)-int
INTERNAL_LOG = $(or $(TMPDIR),/tmp)/$(INTERNAL_PROJECT).log
stack-internal-beside:
	@echo "stack-internal-beside: $(INTERNAL_PROJECT), log in $(INTERNAL_LOG), printed when it ends"; status=0; COMPOSE_PROJECT_NAME=$(INTERNAL_PROJECT) NAVA_CORE_PORT=0 KEYCLOAK_PORT=0 NAVA_OPERATOR_PORT=0 sh deploy/compose/test/stack-test.sh internal >"$(INTERNAL_LOG)" 2>&1 || status=$$?; if [ $$status -ne 0 ]; then COMPOSE_PROJECT_NAME=$(INTERNAL_PROJECT) docker compose $(STACK_FILES) logs --no-color --tail 200 >>"$(INTERNAL_LOG)" 2>&1; fi; COMPOSE_PROJECT_NAME=$(INTERNAL_PROJECT) docker compose $(STACK_FILES) down -v --remove-orphans >>"$(INTERNAL_LOG)" 2>&1; echo "=== stack-internal-beside log"; cat "$(INTERNAL_LOG)"; echo "stack-internal-beside: exit $$status"; exit $$status

# At most STACK_SLOTS compose stacks on the host at once, the rest queued
# (TICK-153 D4); a ci-stack run holds one, or two with STACK_INTERNAL=beside.
# N = 7 from the measured memory, docs/quality/ci-optimizations.md.
# NAVA_STACK_SLOTS=off skips the queue.
# STACK_INTERNAL=after (the default) runs the internal overlay after the main
# stack, on one slot; =beside runs it at the same time, on two. Measured on
# this host, after is faster: two Keycloaks starting at once cost more than
# the overlap saves (669 s against 698 s, docs/quality/ci-optimizations.md).
STACK_SLOTS ?= 7
STACK_INTERNAL ?= after
STACK_LOCK = go run ./tools/ci/racelock -port 47620 -slots $(STACK_SLOTS) -take $(if $(filter after,$(STACK_INTERNAL)),1,2) -env NAVA_STACK_SLOTS -what "compose stack" --

# --- Compose stack ---------------------------------------------------------
# The trace stack test needs every ordinary trace kept.
export OTEL_TAIL_SAMPLE_PERCENT ?= 100
# T28: the stack tests run with the operator profile (Temporal UI, OpenObserve,
# Prometheus) and the test overlay that publishes the Temporal gateway on
# loopback for the SDK test.
# TICK-696: with STACK_TIER set (the ci.yml stack job sets it, with AREAS, on
# the job), the profile comes from the cases that selection runs:
# `run-cases.sh profiles $(JOB)` prints operator when one of them has
# profile=operator. A fast run (STACK_TIER=smoke) runs none, so stack-up,
# image-ci's pull, stack-logs and stack-down all leave the three services out.
# STACK_TIER unset (a laptop): operator, as before. COMPOSE_PROFILES set by the
# caller always wins. A bad registry header stops make here, never an empty
# profile by mistake.
ifeq ($(origin COMPOSE_PROFILES),undefined)
ifneq ($(strip $(STACK_TIER)),)
COMPOSE_PROFILES := $(shell STACK_TIER=$(STACK_TIER) AREAS=$(AREAS) sh deploy/compose/test/run-cases.sh profiles $(JOB) || echo PROFILES-ERROR)
ifneq ($(filter PROFILES-ERROR,$(COMPOSE_PROFILES)),)
$(error run-cases.sh profiles $(JOB) failed (STACK_TIER=$(STACK_TIER) AREAS=$(AREAS)); see the run-cases error above)
endif
else
COMPOSE_PROFILES := operator
endif
endif
export COMPOSE_PROFILES
export COMPOSE_FILE ?= compose.yaml:deploy/compose/compose.test.yaml
# Windows Docker splits COMPOSE_FILE on ";" unless told otherwise.
export COMPOSE_PATH_SEPARATOR ?= :
STACK_FILES := -f compose.yaml -f deploy/compose/compose.internal.yaml
# The compose project: `name: nava` in compose.yaml unless COMPOSE_PROJECT_NAME
# names another.
COMPOSE_PROJECT := $(or $(COMPOSE_PROJECT_NAME),nava)

image:
	docker compose build

# Pull every PUBLISHED_IMAGES entry whose key is published; never fails on a
# miss. Prints and (with GITHUB_ENV) exports PREBUILT_SERVICES.
prebuilt-pull:
	@hits=; for s in $(PUBLISHED_IMAGES); do if sh scripts/ci/prebuilt-image.sh $$s pull; then hits="$$hits $$s"; fi; done; \
	hits=$${hits# }; echo "prebuilt-pull: PREBUILT_SERVICES=$$hits"; \
	if [ -n "$$GITHUB_ENV" ]; then echo "PREBUILT_SERVICES=$$hits" >>"$$GITHUB_ENV"; fi

# Build and push SERVICE's image unless its key is published (the
# prebuilt-images workflow, main only; GH_TOKEN, GH_ACTOR).
prebuilt-publish:
	@[ -n "$(SERVICE)" ] || { echo "prebuilt-publish: set SERVICE to one of $(PUBLISHED_IMAGES)" >&2; exit 2; }
	sh scripts/ci/prebuilt-image.sh $(SERVICE) publish

# The pinned BuildKit for the buildx builder, exported as BUILDKIT_IMAGE
# (GITHUB_ENV); run it before the builder is made (TICK-1472).
buildkit-pull:
	@sh scripts/ci/pull-buildkit.sh

# TICK-1128: when the stack starts the operator profile, pull OpenObserve by
# compose.yaml's digest, from ECR Public or else Docker Hub, and export
# OPENOBSERVE_REPO for the steps that follow (GITHUB_ENV). Fails when both
# refuse. image-ci's registry pull then leaves the service out (PULL_SERVICES:
# compose contacts the registry for a digest ref whatever the policy), and
# stack-up finds the image locally. OPENOBSERVE_REPO unset (a laptop): compose
# pulls every service, as before. A value set by hand skips the same pull and
# is still held to compose.yaml's digest.
openobserve-pull:
	$(if $(findstring operator,$(COMPOSE_PROFILES)),sh scripts/ci/pull-openobserve.sh,@echo "openobserve-pull: skipped, the operator profile is not started")
PULL_SERVICES = $(if $(OPENOBSERVE_REPO),$$(docker compose config --services | grep -vx openobserve))

# CI image build: buildx bake over compose.yaml while the registry images are
# pulled alongside. IMAGE_CACHE=gha keeps the layer cache in the GitHub Actions
# cache (needs a docker-container builder and the Actions runtime env), so an
# unchanged image is a cache hit and a source change rebuilds one layer.
# db-roles and migrate share nava/nava-db; only db-roles writes its cache.
# IMAGE_CACHE=local keeps the layers in the local builder's own BuildKit cache,
# which concurrent builds share safely (a type=local cache directory is not
# safe for two writers at once). With IMAGE_CACHE set, ci-stack builds with image-ci.
# The gha cache-to is best effort (ignore-error=true): concurrent runs that
# export the same scope can race on a blob (BlobNotFound, not_found), and a
# failed cache write must only cost build time, never fail the build.
# cache-to is set only with CACHE_WRITE=true, which ci.yml sets on main
# (TICK-400). Every other ref reads main's layers. A cache written by a task
# branch or a pull request can be read by no other ref, and those caches
# filled the repository's 10 GB and evicted main's.
BAKE_CACHED := db-roles fake-model keycloak nava-core nava-groupsync nava-onboard nava-portal nava-purge nava-relay nava-secrets nava-worker otel-collector temporal-server
# Every compose.yaml service with a build: (TestBakeTargetsCoverCompose).
BAKE_TARGETS := $(BAKE_CACHED) migrate
# Published CI images (TICK-641, TICK-693; docs/quality/ci-pipeline.md
# "Published CI images"): the services the prebuilt-images workflow publishes
# to GHCR from main, keyed on what their build reads
# (scripts/ci/prebuilt-image.sh). make prebuilt-pull pulls each one whose key
# is published, tags it as this run's nava/<service> and writes the hits as
# PREBUILT_SERVICES to GITHUB_ENV; a miss of any kind is not an error. make
# image-ci then bakes every target but PREBUILT_SERVICES, and reads or writes
# no cache for them. PREBUILT_SERVICES unset: bake's default group, every
# target, as before. TestPublishedImageKeyCoversBuild keeps each key covering
# its Dockerfile's COPY/ADD sources.
PUBLISHED_IMAGES := temporal-server keycloak
BAKE_BUILT := $(filter-out $(PREBUILT_SERVICES),$(BAKE_CACHED))
BAKE_ONLY := $(if $(strip $(PREBUILT_SERVICES)),$(filter-out $(PREBUILT_SERVICES),$(BAKE_TARGETS)))
comma := ,
BAKE_CACHE_TO = $(if $(filter true,$(CACHE_WRITE)),--set $(1).cache-to=type=gha$(comma)scope=$(1)$(comma)mode=max$(comma)ignore-error=true)
BAKE_CACHE_GHA := $(foreach t,$(BAKE_BUILT),--set $(t).cache-from=type=gha,scope=$(t) $(call BAKE_CACHE_TO,$(t))) --set migrate.cache-from=type=gha,scope=db-roles
BAKE_CACHE := $(if $(filter gha,$(IMAGE_CACHE)),$(BAKE_CACHE_GHA))
# The registry images come through scripts/ci/pull-stack-images.sh: by digest,
# from the docs/pins.md "Image sources", with a retry (TICK-1472). Compose then
# pulls only what is still missing, so it asks Docker Hub for nothing, and a
# pull that failed fails image-ci with the registry and image named.
PULL_POLICY := --policy missing
#
# IMAGE_THIN=1 (TICK-628): the Go services' images come from
# deploy/compose/Dockerfile.ci, one target per binary, over the binaries
# make ci-binaries built on the host into CI_BIN_DIR, so the build does no
# go build in Docker. Pull request and main push stack runs set it when the
# change does not touch the image build (cichanged -images); the daily run and a
# manual run on main never do (TICK-652). The images keep
# the real Dockerfiles' final stage (TestDockerfileCIMatchesRealFinalStages);
# the risk that a pull request no longer builds the real build stage is
# AR-TICK-628-01. CI_THIN_SERVICES maps each compose service to its target;
# TestThinServicesCoverCompose fails when a Go service of compose.yaml is
# missing from it. The interptest stack worker (compose.test.yaml, profile
# interptest) is built from Dockerfile.ci's nava-worker-interptest target over
# CI_BIN_DIR/nava-worker-interptest (-tags interptest), and tagged directly:
# bake builds compose.yaml only. The interpreter cases start it without
# --build when NAVA_INTERPTEST_PREBUILT=1 (the stack job sets it), so a thin
# run does no go build in Docker at all.
CI_BIN_DIR := .ci-bin
CI_BINARIES := fake-model nava-core nava-db nava-groupsync nava-onboard nava-portal nava-purge nava-relay nava-secrets nava-worker
CI_THIN_SERVICES := db-roles=nava-db migrate=nava-db fake-model=fake-model nava-core=nava-core nava-groupsync=nava-groupsync nava-onboard=nava-onboard nava-portal=nava-portal nava-purge=nava-purge nava-relay=nava-relay nava-secrets=nava-secrets nava-worker=nava-worker
BAKE_THIN := $(foreach m,$(CI_THIN_SERVICES),--set $(word 1,$(subst =, ,$(m))).dockerfile=deploy/compose/Dockerfile.ci --set $(word 1,$(subst =, ,$(m))).target=$(word 2,$(subst =, ,$(m))))
# The base images are fetched one at a time before the bake, and both builds are
# retried when a registry refuses or the network fails, never on a build error
# (TICK-1472). A base image its registry refuses is built from its next source
# in docs/pins.md, by the same digest (scripts/ci/base-sources.sh, TICK-1854);
# BASE_SOURCES holds the source of each one for this run.
# The interptest worker is built here with the real Dockerfiles too: the
# interpreter cases' own `compose up --build` would ask the first source only.
INTERPTEST_BUILD = $(if $(filter 1,$(IMAGE_THIN)),-f deploy/compose/Dockerfile.ci --target nava-worker-interptest,-f deploy/compose/nava-worker/Dockerfile --build-arg NAVA_BUILD_TAGS=interptest)
BAKE_ARGS = -f compose.yaml --load $(BAKE_CACHE) $(if $(filter 1,$(IMAGE_THIN)),$(BAKE_THIN)) $(BAKE_ONLY)
image-ci:
	@echo "image-ci: COMPOSE_PROFILES=$(COMPOSE_PROFILES) (the registry images pulled follow it, TICK-696)"
	@$(if $(filter 1,$(IMAGE_THIN)),for b in $(CI_BINARIES) nava-worker-interptest; do [ -x $(CI_BIN_DIR)/$$b ] || { echo "image-ci: IMAGE_THIN=1 needs $(CI_BIN_DIR)/$$b: run make ci-binaries first" >&2; exit 2; }; done; echo "image-ci: thin CI images from deploy/compose/Dockerfile.ci (IMAGE_THIN=1)";) \
	BASE_SOURCES=$$(mktemp) || exit 1; export BASE_SOURCES; trap 'rm -f "$$BASE_SOURCES"' EXIT; \
	sh scripts/ci/fetch-base-images.sh $(BAKE_ARGS) || exit $$?; \
	{ sh scripts/ci/pull-stack-images.sh >/dev/null && docker compose pull --quiet --ignore-buildable --ignore-pull-failures $(PULL_POLICY) $(PULL_SERVICES); } & pull=$$!; \
	sh scripts/ci/retry-registry.sh sh scripts/ci/base-sources.sh run docker buildx bake $(BAKE_ARGS); status=$$?; \
	[ $$status -ne 0 ] || sh scripts/ci/retry-registry.sh sh scripts/ci/base-sources.sh run docker buildx build --load $(INTERPTEST_BUILD) -t nava/nava-worker-interptest:$${NAVA_IMAGE_TAG:-dev} . || status=$$?; \
	sh scripts/ci/base-sources.sh report; \
	wait $$pull || { pulled=$$?; [ $$status -ne 0 ] || status=$$pulled; }; exit $$status

# The Go service binaries for IMAGE_THIN=1, in one go build with the real
# Dockerfiles' flags, for linux/amd64 (the runner; GOOS/GOARCH override it).
# No build tags: the production nava-worker (TICK-367). Then the interptest
# stack worker, the same package with -tags interptest (the S11a fakes).
# nava-core embeds the widget's CDN build (TICK-837): widget-build, then widget-embed
# (which fails when widget/dist/cdn is missing), before any go build. Needs the Node of widget/.nvmrc.
ci-binaries:
	$(MAKE) --no-print-directory widget-build
	$(MAKE) --no-print-directory widget-embed
	$(MAKE) --no-print-directory console-embed
	$(MAKE) --no-print-directory operator-console-embed
	$(MAKE) --no-print-directory portal-embed
	go version
	CGO_ENABLED=0 GOOS=$${GOOS:-linux} GOARCH=$${GOARCH:-amd64} go build -trimpath -o $(CI_BIN_DIR)/ $(addprefix ./cmd/,$(CI_BINARIES))
	CGO_ENABLED=0 GOOS=$${GOOS:-linux} GOARCH=$${GOARCH:-amd64} go build -trimpath -tags interptest -o $(CI_BIN_DIR)/nava-worker-interptest ./cmd/nava-worker

## Development keys of the secret store (ADR-023 D3) in deploy/compose/secret-keys/
## (git-ignored), which nava-core's mounts need: two key pairs and the pepper. Keeps
## what exists. dev-ca runs it, so every stack start that makes the certificates has them.
dev-secret-keys:
	@sh scripts/dev/secret-keys.sh

stack-up: dev-ca
	@echo "stack-up: COMPOSE_PROFILES=$(COMPOSE_PROFILES) (STACK_TIER=$(or $(STACK_TIER),unset) AREAS=$(or $(AREAS),all) JOB=$(JOB))"
	docker compose up -d

# stack-test-<name>: one case, deploy/compose/test/cases/<name>.sh (make/ fragments with their own recipe override this).
stack-test-%:
	sh deploy/compose/test/stack-test.sh $*

# The compose smoke: GET /healthz from inside the compose network.
smoke: stack-test-smoke

# The internal overlay needs a fresh stack.
stack-internal:
	docker compose down -v
	sh deploy/compose/test/stack-test.sh internal

# TICK-696: the host's memory and each running container's, a snapshot for
# the stack job log (the step after the cases), so a fast and a full run can be
# compared. Never fails the job.
stack-mem:
	@echo "stack-mem: COMPOSE_PROFILES=$(COMPOSE_PROFILES)"; free -m 2>/dev/null || true; \
	ids=$$(docker compose $(STACK_FILES) ps -q); [ -z "$$ids" ] || docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}' $$ids || true

stack-logs:
	docker compose $(STACK_FILES) logs --no-color --tail 200

stack-down:
	docker compose $(STACK_FILES) down -v

