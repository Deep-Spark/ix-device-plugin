# Copyright (c) 2024, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
# All Rights Reserved.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

GO := go
DOCKER := docker
BUILDX ?= $(DOCKER) buildx
MKDIR ?= mkdir

include $(CURDIR)/versions.mk

GOWORK_FILE := $(strip $(shell $(GO) env GOWORK))
USE_GOWORK := $(if $(and $(GOWORK_FILE),$(filter-out off,$(GOWORK_FILE))),1,0)
MOD_PREP_TARGET := vendor
ifeq ($(USE_GOWORK),1)
MOD_PREP_TARGET :=
endif

BUILD_DIR := build
CMDS := $(patsubst ./cmd/%/,%,$(sort $(dir $(wildcard ./cmd/*/))))
CMD_TARGETS := $(patsubst %,build-cmd-%, $(CMDS))

ifeq ($(REGISTRY),)
IMG_NAME := ix-device-plugin:$(VERSION)-$(ARCH)
MULTI_ARCH_IMG_NAME := ix-device-plugin:$(VERSION)
else
IMG_NAME := $(REGISTRY)/ix-device-plugin:$(VERSION)-$(ARCH)
MULTI_ARCH_IMG_NAME := $(REGISTRY)/ix-device-plugin:$(VERSION)
endif

PATCH_ARCH ?= arm64
ifeq ($(REGISTRY),)
PATCH_IMG_NAME := ix-device-plugin:$(VERSION)-$(PATCH_ARCH)
else
PATCH_IMG_NAME := $(REGISTRY)/ix-device-plugin:$(VERSION)-$(PATCH_ARCH)
endif

# Helm chart for OCI push
CHART_NAME := $(shell grep '^name:' deployment/helm/ix-device-plugin/Chart.yaml | awk '{print $$2}')
CHART_VERSION := $(shell grep '^version:' deployment/helm/ix-device-plugin/Chart.yaml | awk '{print $$2}')
# Default push tag is Chart.yaml version + date (e.g. 1.2.0-20261016), not the release version.
CHART_TAG ?= $(CHART_VERSION)-$(shell date +%Y%m%d)
CHART_PACKAGE := $(CHART_NAME)-$(CHART_TAG).tgz

.PHONY: all
all: image

.PHONY: plugin
plugin: $(CMD_TARGETS)

.PHONY: $(CMD_TARGETS)
$(CMD_TARGETS): build-cmd-%: $(MOD_PREP_TARGET)
	$(MKDIR) -p $(BUILD_DIR)
	GOTOOLCHAIN=go1.26.9 GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=1 \
	$(GO) \
	build \
	-o \
	$(BUILD_DIR)/$* \
	./cmd/$*

.PHONY: image
image: plugin
	$(DOCKER) build \
		-t $(IMG_NAME) \
		--build-arg EXEC=$(BUILD_DIR)/$(TARGET) \
		--build-arg IXFD_EXEC=$(BUILD_DIR)/$(IXFD_TARGET) \
		-f docker/Dockerfile \
	        .

.PHONY: image-push
image-push:
	# Push a single-arch image tag, e.g. :5.1.0-x86_64 or :5.1.0-arm64.
	DOCKER_BUILDKIT=1 $(BUILDX) build \
		--platform linux/$(DOCKER_ARCH) \
		--push \
		-t $(IMG_NAME) \
		--build-arg EXEC=$(BUILD_DIR)/$(TARGET) \
		--build-arg IXFD_EXEC=$(BUILD_DIR)/$(IXFD_TARGET) \
		-f docker/Dockerfile \
	        .

.PHONY: image-multi
image-multi:
	# Create/overwrite the unified multi-arch tag from the current ARCH tag.
	$(BUILDX) imagetools create \
		-t $(MULTI_ARCH_IMG_NAME) \
		$(IMG_NAME)
	$(BUILDX) imagetools inspect $(MULTI_ARCH_IMG_NAME)

.PHONY: image-patch
image-patch:
	# Append a single-arch image into existing unified multi-arch tag.
	$(BUILDX) imagetools create \
		--append \
		-t $(MULTI_ARCH_IMG_NAME) \
		$(PATCH_IMG_NAME)
	$(BUILDX) imagetools inspect $(MULTI_ARCH_IMG_NAME)

.PHONY: image-patch-arm
image-patch-arm:
	$(MAKE) PATCH_ARCH=arm64 image-patch

.PHONY: chart-push
chart-push:
	@echo "Packaging chart $(CHART_NAME) version $(CHART_TAG)..."
	helm package deployment/helm/ix-device-plugin --version $(CHART_TAG)
	@echo "Pushing $(CHART_PACKAGE) to OCI registry..."
	helm push $(CHART_PACKAGE) oci://$(REGISTRY)
	rm -f $(CHART_PACKAGE)


.PHONY: vendor
vendor:
	GOWORK=off $(GO) mod tidy
	GOWORK=off $(GO) mod vendor
	GOWORK=off $(GO) mod verify

.PHONY: clean
clean:
	rm -fr $(BUILD_DIR)
	rm -f $(CHART_PACKAGE)

.PHONY: test-e2e
test-e2e:
	$(GO) test ./tests/e2e -v

.PHONY: test-e2e-dev
test-e2e-dev:
	./tests/local.sh dev-kind