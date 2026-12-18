# One check and one install for the CLI, the daemon and the Rex extension.

GO_PACKAGES = ./workg/... ./rex/... ./workgraphd/contract/...

.PHONY: test test-workg test-rex test-workgraphd install

# Run this target before each change goes out. A Workgraph host finds it as
# the check of this repository.
test: test-workg test-rex test-workgraphd

test-workg:
	test -z "$$(gofmt -l workg rex workgraphd/contract)"
	go vet $(GO_PACKAGES)
	go test $(GO_PACKAGES)

test-rex:
	cd rex && lua test.lua

test-workgraphd: workgraphd/node_modules
	cd workgraphd && npm run typecheck && npm test

workgraphd/node_modules: workgraphd/package-lock.json
	cd workgraphd && npm ci
	@touch $@

# Install the CLI, the daemon and the Rex extension on this host.
install:
	scripts/install.sh
