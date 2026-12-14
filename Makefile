#!/usr/bin/make -f

BRANCH := $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo "unknown")
COMMIT := $(shell git log -1 --format='%H' 2>/dev/null || echo "unknown")
BUILDDIR ?= $(CURDIR)/build

# Every Go module in the repository, dependencies first. The go tool stops at
# module boundaries, so ./... from the root covers only app and cmd; anything
# meant to cover the whole repository loops over this list.
MODULES := api access feeexempt x/license x/license/precompile x/network x/distro .

# Build tags
build_tags = netgo
build_tags += $(BUILD_TAGS)
build_tags := $(strip $(build_tags))

# Linker flags
ldflags = -X github.com/cosmos/cosmos-sdk/version.Name=nodelabs \
	-X github.com/cosmos/cosmos-sdk/version.AppName=nodelabsd \
	-X github.com/cosmos/cosmos-sdk/version.Version=$(shell git describe --tags --always 2>/dev/null || echo "dev") \
	-X github.com/cosmos/cosmos-sdk/version.Commit=$(COMMIT)

# DISTRO_START_DATE, when set (YYYY-MM-DD, UTC), is compiled in as the first
# date of the app's distro types (app.DistroStartDate) by build and install.
# Unset, the date in app/distro_types.go is used, so a plain build is the
# same on any day. sh-testnet sets it to the day the local chain starts.
ifneq ($(strip $(DISTRO_START_DATE)),)
  ldflags += -X github.com/nodelabs-sdk/nodelabs/app.DistroStartDate=$(DISTRO_START_DATE)
endif

BUILD_FLAGS := -tags "$(build_tags)" -ldflags '$(ldflags)'

###############################################################################
###                                Build                                    ###
###############################################################################

all: build

build: go.sum
	@echo "--> Building nodelabsd"
	@CGO_ENABLED=1 go build -mod=readonly $(BUILD_FLAGS) -o $(BUILDDIR)/nodelabsd ./cmd/nodelabsd

install: go.sum
	@echo "--> Installing nodelabsd"
	@CGO_ENABLED=1 go install -mod=readonly $(BUILD_FLAGS) ./cmd/nodelabsd

go.sum: go.mod
	@echo "--> Ensuring dependencies have not been modified"
	@go mod verify
	@go mod tidy

tidy:
	@for m in $(MODULES); do \
		echo "--> Tidying $$m"; \
		(cd $$m && go mod tidy) || exit 1; \
	done

###############################################################################
###                                Testing                                  ###
###############################################################################

test:
	@for m in $(MODULES); do \
		echo "--> Running tests in $$m"; \
		(cd $$m && go test -race ./...) || exit 1; \
	done

###############################################################################
###                                Linting                                  ###
###############################################################################

lint:
	@for m in $(MODULES); do \
		echo "--> Running linter in $$m"; \
		(cd $$m && golangci-lint run --timeout=10m) || exit 1; \
	done

###############################################################################
###                                Protobuf                                 ###
###############################################################################

DOCKER := $(shell which docker)
CURRENT_UID := $(shell id -u)
CURRENT_GID := $(shell id -g)

protoVer=0.13.2
protoImageName=ghcr.io/cosmos/proto-builder:$(protoVer)
protoImage="$(DOCKER)" run -e BUF_CACHE_DIR=/tmp/buf --rm -v "$(CURDIR)":/workspace:rw --user $(CURRENT_UID):$(CURRENT_GID) --workdir /workspace $(protoImageName)

proto-all: proto-format proto-lint proto-gen format

proto-gen:
	@echo "Generating Protobuf files"
	@$(protoImage) sh ./scripts/protocgen.sh
	@$(MAKE) tidy

proto-swagger-gen:
	@echo "Generating OpenAPI file"
	@$(protoImage) sh ./scripts/protoc-swagger-gen.sh

proto-format:
	@echo "Formatting Protobuf files"
	@$(protoImage) find ./ -name "*.proto" -exec clang-format -i {} \;

proto-lint:
	@echo "Linting Protobuf files"
	@$(protoImage) sh -c "cd proto && buf lint --error-format=json"

###############################################################################
###                            Local Testnet                                ###
###############################################################################

# sh-testnet installs nodelabsd and starts a fresh local chain whose distro
# types start on the UTC date of its genesis. The time is read once, here,
# and given to both the build (DISTRO_START_DATE) and the script
# (GENESIS_TIME), so a run near midnight cannot build for one date and make
# its genesis on the next. Either may be set to choose it; the script
# refuses a combination the distro module would refuse.
sh-testnet:
	@genesis_time='$(GENESIS_TIME)'; \
	if [ -z "$$genesis_time" ]; then genesis_time=$$(date -u +%Y-%m-%dT%H:%M:%SZ); fi; \
	start_date='$(DISTRO_START_DATE)'; \
	if [ -z "$$start_date" ]; then start_date=$${genesis_time%%T*}; fi; \
	$(MAKE) install DISTRO_START_DATE="$$start_date" && \
	DISTRO_START_DATE="$$start_date" GENESIS_TIME="$$genesis_time" ./scripts/testnet.sh -y

.PHONY: all build install tidy test lint proto-all proto-gen proto-swagger-gen proto-format proto-lint sh-testnet
