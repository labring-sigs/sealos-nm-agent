ENV_FILE ?= make.env
ifneq ($(wildcard $(ENV_FILE)),)
include $(ENV_FILE)
export $(shell sed 's/=.*//' $(ENV_FILE))
endif
# The following variable can be configured via `make.env`
PROJECT_NAME ?= sealos-nm-agent
PROJECT_TEST_NAME ?= sealos-nm-agent-test
CLUSTER_IMAGE_NAME ?= sealos-nm-agent-cluster
REV ?= $(shell git rev-parse --short HEAD)
PUBLIC_REPO ?= ghcr.io/labring-sigs
IMG ?= $(PUBLIC_REPO)/$(PROJECT_NAME)
TEST_IMG ?= $(PUBLIC_REPO)/$(PROJECT_TEST_NAME)
CLUSTER_IMG ?= $(PUBLIC_REPO)/$(CLUSTER_IMAGE_NAME)
TAG ?= $(IMG):$(REV)
LATEST_TAG ?= $(IMG):latest
TEST_TAG ?= $(TEST_IMG):$(REV)
CLUSTER_TAG ?= $(CLUSTER_IMG):$(REV)
ARCH ?= $(shell go env GOARCH)
DOCKER ?= docker
HELM ?= helm
SEALOS ?= sealos
SHELLCHECK ?= shellcheck
# Setting SHELL to bash allows bash commands to be executed by recipes.
# Options are set to exit when a recipe line exits non-zero or a piped command fails.
SHELL = /usr/bin/env bash -o pipefail
.SHELLFLAGS = -ec

# The development version of clang is distributed as the 'clang' binary,
# while stable/released versions have a version number attached.
# Pin the default clang to a stable version.
CLANG ?= clang
STRIP ?= llvm-strip
OBJCOPY ?= llvm-objcopy
CFLAGS := -O2 -g -Wall -Werror -fno-stack-protector $(CFLAGS)

.DEFAULT_TARGET = all

.PHONY: all
all: generate fmt

.PHONY: fmt
fmt:
	go fmt ./...
	find . -type f -name "*.c" | xargs clang-format -i

.PHONY: generate ## $BPF_CLANG is used in go:generate invocations.
generate: export BPF_CLANG := $(CLANG)
generate: export BPF_CFLANGS := $(CFLAGS)
generate:
	go generate ./...

.PHONY: helm-lint
helm-lint:
	$(HELM) lint charts/sealos-nm-agent

.PHONY: helm-template
helm-template:
	$(HELM) template sealos-nm-agent charts/sealos-nm-agent -n sealos-system

.PHONY: shellcheck
shellcheck:
	$(SHELLCHECK) cluster_image/entrypoint.sh

.PHONY: cluster-image-build
cluster-image-build: helm-lint
	rm -rf cluster_image/charts cluster_image/registry
	mkdir -p cluster_image/charts
	cp -R charts/sealos-nm-agent cluster_image/charts/sealos-nm-agent
	scan_dir="$$(mktemp -d)" && trap 'rm -rf "$$scan_dir"' EXIT; \
	mkdir -p "$$scan_dir/manifests"; \
	$(HELM) template sealos-nm-agent cluster_image/charts/sealos-nm-agent -n sealos-system > "$$scan_dir/manifests/default.yaml"; \
	$(HELM) template sealos-nm-agent cluster_image/charts/sealos-nm-agent -n sealos-system --set hostTraffic.enabled=true > "$$scan_dir/manifests/host-traffic.yaml"; \
	$(SEALOS) registry save --registry-dir=cluster_image/registry --arch "$(ARCH)" "$$scan_dir"; \
	$(SEALOS) --storage-driver vfs build --platform "linux/$(ARCH)" -t "$(CLUSTER_TAG)" -f cluster_image/Kubefile cluster_image

.PHONY: image-build
image-build: generate
	${DOCKER} build -t ${TAG} -f ./build/docker/main/Dockerfile .

.PHONY: image-push
image-push:
	${DOCKER} push ${TAG}

.PHONY: image-publish
image-publish: image-build
	${DOCKER} tag ${TAG} ${LATEST_TAG}
	${DOCKER} push ${TAG}
	${DOCKER} push ${LATEST_TAG}

.PHONY: image-build-test
image-build-test: generate
	${DOCKER} build -t ${TEST_TAG} -f ./build/docker/test/Dockerfile .

.PHONY: image-push-test
image-push-test: image-build-test
	${DOCKER} push ${TEST_TAG}
