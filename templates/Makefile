ROOT_DIR?=$(abspath ..)
include $(ROOT_DIR)/build/makefiles/general.makefile


.PHONY: _dev-env-up
_dev-env-up:
	@echo "Nothing to do"


.PHONY: _dev-env-down
_dev-env-down:
	@echo "Nothing to do"


.PHONY: _dev-env-build
_dev-env-build:
	@echo "Nothing to do"


.PHONY: lint
lint: ## Lint and format-check every template frontend with Biome.
	nix develop .\#$(NAME) -c biome check */frontend


.PHONY: format
format: ## Format every template frontend and apply Biome's safe fixes.
	nix develop .\#$(NAME) -c biome check --write */frontend
