REGISTRY ?= registry.iluvatar.com.cn/k8s
VERSION ?= 5.1.0
TARGET := ix-device-plugin
IXFD_TARGET := ix-feature-discovery
ARCH ?= x86_64
GOOS := linux
GOARCH := amd64
DOCKER_ARCH := amd64
ifeq ($(ARCH),arm64)
GOARCH := arm64
DOCKER_ARCH := arm64
endif
ifeq ($(ARCH),aarch64)
GOARCH := arm64
DOCKER_ARCH := arm64
endif