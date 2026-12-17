.PHONY: build package source
build:
	python3 scripts/release.py build

package:
	python3 scripts/release.py package

source:
	python3 scripts/release.py source
