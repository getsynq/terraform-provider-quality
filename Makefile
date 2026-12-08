.PHONY: build test testacc vet generate docs fmt validate-examples

build:
	go build ./...

test:
	go test ./...

# Acceptance tests create real objects. They need QUALITY_CLIENT_ID,
# QUALITY_CLIENT_SECRET and QUALITY_API_ENDPOINT of a test workspace.
testacc:
	TF_ACC=1 go test ./... -v -timeout 30m

vet:
	go vet ./...

# Regenerates the resource schemas from the pinned public protos, then the docs.
generate:
	./scripts/check-api-pin.sh
	go generate ./...
	$(MAKE) docs

docs:
	go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate --provider-name quality

fmt:
	gofmt -w .
	terraform fmt -recursive ./examples/ || tofu fmt -recursive ./examples/

# Runs tofu validate (or terraform validate) on each example, with a local build.
validate-examples:
	./scripts/validate-examples.sh
