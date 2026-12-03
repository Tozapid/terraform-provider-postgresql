TEST?=$$(go list ./...)
GOFMT_FILES?=$$(find . -name '*.go')

default: build

build: fmtcheck
	go install

test: fmtcheck
	@"$(CURDIR)/tests/gotest.sh" $(TEST) $(TESTARGS) -timeout=30s -parallel=4

testacc_setup: fmtcheck
	@sh -c "'$(CURDIR)/tests/testacc_setup.sh'"

testacc_cleanup: fmtcheck
	@sh -c "'$(CURDIR)/tests/testacc_cleanup.sh'"

testacc: fmtcheck
	@sh -c "'$(CURDIR)/tests/testacc_full.sh'"

vet:
	go vet ./...

fmt:
	gofmt -w $(GOFMT_FILES)

fmtcheck:
	@sh -c "'$(CURDIR)/.github/scripts/gofmtcheck.sh'"

MARKDOWNLINT_IMAGE=davidanson/markdownlint-cli2:v0.18.1

mdlint:
	docker run --rm -v "$(CURDIR):/workdir" $(MARKDOWNLINT_IMAGE)

mdlint-fix:
	docker run --rm -v "$(CURDIR):/workdir" --entrypoint markdownlint-cli2 $(MARKDOWNLINT_IMAGE) --fix

.PHONY: build test testacc vet fmt fmtcheck mdlint mdlint-fix

