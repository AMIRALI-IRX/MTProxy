# MTProxy — developer shortcuts.
# Runtime control is the `mtproxy` CLI; this file is only for working on the code.
PY ?= python3
VENV := .venv
ifeq ($(OS),Windows_NT)
BIN := $(VENV)/Scripts
else
BIN := $(VENV)/bin
endif
PYBIN := $(CURDIR)/$(BIN)/python

.DEFAULT_GOAL := help
.PHONY: help venv test lint fmt check scripts clean

help:  ## Show available targets
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

venv:  ## Create .venv and install runtime + test dependencies
	$(PY) -m venv $(VENV)
	$(PYBIN) -m pip install -q -U pip
	$(PYBIN) -m pip install -q -r backend/requirements.txt ruff

test: venv  ## Run the test suite
	cd backend && "$(PYBIN)" -m pytest tests -q

lint: venv  ## Lint the backend with ruff
	"$(CURDIR)/$(BIN)/ruff" check backend --config backend/pyproject.toml

fmt: venv  ## Format the backend with ruff
	"$(CURDIR)/$(BIN)/ruff" format backend

scripts:  ## Syntax-check every shell script
	@for f in scripts/*.sh; do bash -n "$$f" && echo "ok   $$f"; done

check: lint scripts test  ## Everything CI runs

clean:  ## Remove caches and the virtualenv
	rm -rf $(VENV) .pytest_cache backend/.pytest_cache backend/**/__pycache__ .ruff_cache
