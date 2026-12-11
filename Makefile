BINARY := histdx
GO      ?= go
VERSION_TAG := $(shell git describe --tags --exact-match 2>/dev/null)
VERSION ?= $(if $(VERSION_TAG),$(patsubst v%,%,$(VERSION_TAG)),0.20.8)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X main.version=$(VERSION)

PKG_ARCH ?= amd64
NFPMPKG  ?= nfpm

.PHONY: build run demo test test-race vet fmt fmt-check install clean snapshot bench \
	dist package-binary package-nfpm-config package-deb package-rpm package-nfpm \
	package-nfpm-all release

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

run: build
	./$(BINARY)

demo: build
	./$(BINARY) demo

install:
	CGO_ENABLED=0 $(GO) install -trimpath -ldflags "$(LDFLAGS)" .

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -l -w .

fmt-check:
	@test -z "$$(gofmt -l $$(find . -name '*.go' -not -path './dist/*'))" || { \
		gofmt -l $$(find . -name '*.go' -not -path './dist/*'); exit 1; }

snapshot: build
	./$(BINARY) snapshot --demo --w 118 --h 32

bench: build
	./$(BINARY) bench --events 500000

clean:
	rm -rf dist bin
	rm -f $(BINARY)

# Source tarball for a tagged release. The release workflow uploads it and the
# Homebrew formula points at it.
dist:
	mkdir -p dist
	git archive --format=tar.gz --prefix=$(BINARY)-$(VERSION)/ \
		-o dist/$(BINARY)-$(VERSION).tar.gz HEAD

# ── Linux packages via nfpm (cross-buildable from macOS or Linux) ───────────
# nfpm: https://nfpm.goreleaser.com
package-binary:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=$(PKG_ARCH) $(GO) build -trimpath -buildvcs=false \
		-ldflags "$(LDFLAGS)" -o dist/$(BINARY) .

package-nfpm-config: package-binary
	@command -v $(NFPMPKG) >/dev/null 2>&1 || { echo "nfpm is required: https://nfpm.goreleaser.com"; exit 1; }
	@sed -e 's/^arch: .*/arch: $(PKG_ARCH)/' -e 's/^version: .*/version: $(VERSION)/' \
		packaging/nfpm.yaml > dist/nfpm.yaml

package-deb: package-nfpm-config
	$(NFPMPKG) package --config dist/nfpm.yaml --packager deb --target dist

package-rpm: package-nfpm-config
	$(NFPMPKG) package --config dist/nfpm.yaml --packager rpm --target dist

package-nfpm: package-deb package-rpm

package-nfpm-all:
	$(MAKE) package-nfpm PKG_ARCH=amd64
	$(MAKE) package-nfpm PKG_ARCH=arm64

release:
	./scripts/release.sh $(VERSION)
