ROOT_DIR?=$(abspath ../)
include $(ROOT_DIR)/build/makefiles/general.makefile

TAG_NAME=@nhost/dashboard


.PHONY: dev-env-cli-up
dev-env-cli-up: dev-env-cli-build  ## Starts the CLI using the dev dashboard
	./dev-env-cli.sh up


.PHONY: dev-env-cli-up
dev-env-cli-down: ## Stops the CLI using the dev dashboard
	./dev-env-cli.sh down


.PHONY: dev-env-cli-build
dev-env-cli-build: build-docker-image  ## Build the docker image with the dev dashboard


.PHONY: dev-env-docs-screenshots-build
dev-env-docs-screenshots-build: dev-env-cli-build  ## Load local images for documentation screenshots
	@if [ -n "$${NIX_CACHE_ROOTS:-}" ]; then \
		nix path-info --derivation .\#packages.$(ARCH)-linux.clamav-docker-image >> "$$NIX_CACHE_ROOTS"; \
	fi
	$(MAKE) -C "$(ROOT_DIR)/services/storage" build-docker-image-clamav-dev


.PHONY: _dev-env-up
_dev-env-up:
	@echo "Nothing to do"


.PHONY: _dev-env-down
_dev-env-down:
	@echo "Nothing to do"


.PHONY: _dev-env-build
_dev-env-build:
	@echo "Nothing to do"


.PHONY: changelog-bump-refs
changelog-bump-refs:  ## Bump nhost/dashboard image refs in CLI source and docs
	@find $(ROOT_DIR)/cli -type f -exec sed -i 's|"nhost/dashboard:[^"]*"|"nhost/dashboard:$(VERSION)"|g' {} +
	@sed -i 's|"nhost/dashboard:[^"]*"|"nhost/dashboard:$(VERSION)"|g' $(ROOT_DIR)/docs/src/content/docs/reference/cli/commands.mdx
