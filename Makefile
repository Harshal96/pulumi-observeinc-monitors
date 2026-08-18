# PACK is the Pulumi package/schema name ("observe:index/..." tokens, binary
# names). It intentionally does not match REPO: it tracks the product
# (observeinc/observe upstream), while REPO is this repository's actual name.
PACK            := observe
ORG             := Harshal96
REPO            := pulumi-observeinc-monitors
PROJECT         := github.com/$(ORG)/$(REPO)
PROVIDER_PATH   := provider
VERSION_PATH    := $(PROVIDER_PATH)/pkg/version.Version
CODEGEN         := pulumi-tfgen-$(PACK)
PROVIDER        := pulumi-resource-$(PACK)
TESTPARALLELISM := 4
WORKING_DIR     := $(shell pwd)
SCHEMA_PATH     := $(WORKING_DIR)/provider/cmd/$(PROVIDER)/schema.json

# Local and branch builds use this unless PROVIDER_VERSION is set by CI.
PROVIDER_VERSION ?= 0.1.0-alpha.0+dev
VERSION_FLAGS    := -ldflags "-X $(PROJECT)/$(VERSION_PATH)=$(PROVIDER_VERSION)"

# Example conversion must be on: the Pulumi Registry renders per-language
# examples from the upstream Terraform docs embedded in the schema.
export PULUMI_CONVERT := 1
# Upstream leaves ~30% of inputs undocumented; docs.go backfills the monitor
# surface. Do not flip this to true until upstream closes the rest.
export PULUMI_MISSING_DOCS_ERROR := false

.PHONY: default
default: provider

.PHONY: ensure
ensure: upstream
	cd provider && go mod tidy

# The upstream Terraform provider is a git submodule pinned to a release tag.
.PHONY: upstream
upstream:
	@test -f upstream/go.mod || git submodule update --init --recursive

.PHONY: tfgen
tfgen: upstream bin/$(CODEGEN)
	bin/$(CODEGEN) schema --out provider/cmd/$(PROVIDER)
	@echo "wrote $(SCHEMA_PATH)"

# CI gate: regenerating the schema must be a no-op on a clean tree.
.PHONY: tfgen_check
tfgen_check: tfgen
	@git diff --exit-code -- provider/cmd/$(PROVIDER)/schema.json \
		provider/cmd/$(PROVIDER)/bridge-metadata.json \
		|| (echo "ERROR: schema is stale. Run 'make tfgen' and commit the result." && exit 1)

bin/$(CODEGEN): upstream
	cd provider && go build -o $(WORKING_DIR)/bin/$(CODEGEN) $(VERSION_FLAGS) $(PROJECT)/provider/cmd/$(CODEGEN)

.PHONY: provider
provider: tfgen
	cd provider && go build -o $(WORKING_DIR)/bin/$(PROVIDER) $(VERSION_FLAGS) $(PROJECT)/provider/cmd/$(PROVIDER)

.PHONY: build_sdks
build_sdks: build_nodejs build_python build_go build_dotnet build_java

# SDK codegen needs the Pulumi CLI on PATH: https://www.pulumi.com/docs/install/
define gen_sdk
	pulumi package gen-sdk $(SCHEMA_PATH) --language $(1) --out sdk/
endef

.PHONY: build_nodejs
build_nodejs: provider
	rm -rf sdk/nodejs
	$(call gen_sdk,nodejs)
	cd sdk/nodejs && npm install && npm run build

.PHONY: build_python
build_python: provider
	rm -rf sdk/python
	$(call gen_sdk,python)

.PHONY: build_go
build_go: provider
	rm -rf sdk/go
	$(call gen_sdk,go)

.PHONY: build_dotnet
build_dotnet: provider
	rm -rf sdk/dotnet
	$(call gen_sdk,dotnet)

.PHONY: build_java
build_java: provider
	rm -rf sdk/java
	$(call gen_sdk,java)

.PHONY: test
test:
	cd provider && go test -v -count=1 -parallel $(TESTPARALLELISM) ./...

.PHONY: test_short
test_short:
	cd provider && go test -short -count=1 -parallel $(TESTPARALLELISM) ./...

# Rewrites the gRPC fixtures in provider/testdata. Review the resulting diff.
.PHONY: record_golden
record_golden:
	cd provider && GEN_GOLDEN=1 go test -count=1 -run TestRecordGoldenLogs .

.PHONY: lint
lint:
	cd provider && golangci-lint run --timeout 10m

.PHONY: fmt
fmt:
	cd provider && gofmt -w -s .

.PHONY: install
install: provider
	cp bin/$(PROVIDER) $(shell go env GOPATH)/bin/

.PHONY: clean
clean:
	rm -rf bin sdk/nodejs sdk/python sdk/go sdk/dotnet sdk/java
