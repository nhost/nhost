ROOT_DIR ?= $(abspath ../..)
include $(ROOT_DIR)/build/makefiles/general.makefile

export GIT_CLIFF__BUMP__INITIAL_TAG := $(TAG_NAME)@0.1.0

# The engine check does not require live services.
.PHONY: _dev-env-build _dev-env-up _dev-env-down
_dev-env-build _dev-env-up _dev-env-down:

.PHONY: integration
export AUTH_IMAGE STORAGE_IMAGE CONSTELLATION_IMAGE ENGINE_INTEGRATION_ROUNDTRIP_REQUIRED
integration: ## Run isolated live contracts against an explicit ENGINE_IMAGE tag or digest.
	cd $(ROOT_DIR) && go test -v -tags integration -count=1 -timeout 25m ./services/engine/test/integration/...
