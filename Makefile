VERSION ?= dev
COMMIT ?=
ZIG ?= zig
OUT ?= kastty

GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)

ZIG_TARGET_darwin_arm64 := aarch64-macos
ZIG_TARGET_darwin_amd64 := x86_64-macos
ZIG_TARGET_linux_amd64 := x86_64-linux-gnu.2.28
ZIG_TARGET_linux_arm64 := aarch64-linux-gnu.2.28
ZIG_TARGET := $(ZIG_TARGET_$(GOOS)_$(GOARCH))
LIBGHOSTTY_TARGET ?= $(if $(ZIG_TARGET),$(ZIG_TARGET),native)

CGO_OPT ?= -O2 -g
# cgo passes the archive per cgo package, which Apple's linker warns about.
CGO_LINK_darwin := -Wl,-no_warn_duplicate_libraries

CGO_ENV = prefix=$$(ZIG="$(ZIG)" scripts/libghostty-vt.sh $(LIBGHOSTTY_TARGET)) && \
	CGO_ENABLED=1 CGO_CFLAGS="$(CGO_OPT) -I$$prefix/include" \
	CGO_LDFLAGS="$(CGO_OPT) $(CGO_LINK_$(GOOS)) $$prefix/lib/libghostty-vt.a"

GO_BUILD_FLAGS = -trimpath -ldflags "-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)"

# zig cc ignores the linker's -s when CGO_LDFLAGS contains -g.
RELEASE_CGO_OPT_linux := -O2
RELEASE_ENV_linux = CC="$(ZIG) cc -target $(ZIG_TARGET)"
# Darwin releases use the host clang because Go's net package requires -lresolv.
# Set the minimum explicitly because clang defaults to the host macOS version.
RELEASE_CGO_OPT_darwin := -O2 -g -mmacosx-version-min=13.0

.PHONY: web libghostty build release-target test fmt lint check

web:
	bun run build:web

libghostty:
	ZIG="$(ZIG)" scripts/libghostty-vt.sh $(LIBGHOSTTY_TARGET)

build: web
	$(CGO_ENV) go build $(GO_BUILD_FLAGS) -o $(OUT) ./cmd/kastty

release-target: LIBGHOSTTY_TARGET = $(ZIG_TARGET)
release-target: CGO_OPT = $(RELEASE_CGO_OPT_$(GOOS))
release-target: web
	@test -n "$(ZIG_TARGET)" || { echo "unsupported target: $(GOOS)/$(GOARCH)" >&2; exit 1; }
	$(CGO_ENV) GOOS=$(GOOS) GOARCH=$(GOARCH) $(RELEASE_ENV_$(GOOS)) \
		go build $(GO_BUILD_FLAGS) -o $(OUT) ./cmd/kastty

test:
	$(CGO_ENV) go test -race ./...
	bun test web

fmt:
	golangci-lint fmt

lint:
	@built=$$(sed -n 's/^GHOSTTY_COMMIT=//p' scripts/libghostty-vt.sh) && \
		flake=$$(sed -n 's|.*"github:ghostty-org/ghostty/\([0-9a-f]*\)".*|\1|p' flake.nix) && \
		test -n "$$built" && test "$$flake" = "$$built" || \
		{ echo "flake.nix: the ghostty input is $$flake, but scripts/libghostty-vt.sh builds $$built" >&2; exit 1; }
	$(CGO_ENV) golangci-lint run
	bun run biome check .
	bun run typecheck

check: lint test
