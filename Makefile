BINARY := fm
SRC := ./cmd/fm
BIN_DIR := bin
# Not GOFLAGS/LDFLAGS: the go command and the C linker read those themselves.
GO_BUILDFLAGS ?= -trimpath
GO_LDFLAGS ?= -s -w
TAGS ?=
DESTDIR ?=
# Unstaged, a user who cannot write /usr/local/bin installs for itself, under
# ~/.local. sudo make install is system-wide.
USER_INSTALL != [ -z '$(DESTDIR)' ] && [ "$$(id -u)" != 0 ] && [ ! -w /usr/local/bin ] && echo yes || echo no
PREFIX_DEFAULT != [ '$(USER_INSTALL)' = yes ] && echo "$$HOME/.local" || echo /usr/local
PREFIX ?= $(PREFIX_DEFAULT)
# FreeBSD packages each Go release under its own name: go.mod's 1.27 is go127.
GO_DEFAULT != uname -s | grep -q FreeBSD && sed -n 's/^go \([0-9]*\)\.\([0-9]*\).*/go\1\2/p' go.mod 2>/dev/null | grep . || echo go
GO ?= $(GO_DEFAULT)
# purego, which loads the window's Xlib, EGL and GL, builds its FreeBSD fakecgo
# as std to link with cgo off
GUI_GCFLAGS != goos=$$($(GO) env GOOS 2>/dev/null || uname -s | tr '[:upper:]' '[:lower:]'); \
	[ "$$goos" != freebsd ] || echo '-gcflags=github.com/ebitengine/purego/internal/fakecgo=-std'
# The window's font is the terminal module's Hack, whose license travels with
# every binary that embeds it; the module is downloaded once a build has run.
FONT_LICENSE = dir=$$($(GO) list -m -f '{{.Dir}}' github.com/lixenwraith/terminal); \
	install -m 0644 "$${dir:-vendor/github.com/lixenwraith/terminal}/atlas/LICENSE" $(BIN_DIR)/LICENSE.font

.DEFAULT_GOAL := help
# Goals run in the order given, so make release install installs what it built.
.NOTPARALLEL:

.PHONY: help check-go dev release gui cli run test verify install uninstall clean

help:
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@echo "  dev       Build $(BIN_DIR)/$(BINARY) with the race detector and debug symbols"
	@echo "  release   Build $(BIN_DIR)/$(BINARY) optimized (stripped, trimmed, cgo off): the terminal,"
	@echo "            and the desktop window -g opens"
	@echo "  gui       Build $(BIN_DIR)/$(BINARY)-gui, the release opening the window by default (-g=false: the terminal)"
	@echo "  cli       Build $(BIN_DIR)/$(BINARY)-cli, the terminal alone: no window, for a machine with no X"
	@echo "  run       Build (dev) and run in this terminal"
	@echo "  test      Run the tests with the race detector"
	@echo "  verify    Run test, vet, gofmt, and the builds without the window and for FreeBSD"
	@echo "  install   Install the binaries built, the licenses and the docs under $(PREFIX); build first,"
	@echo "            as in make release install. A user who cannot write /usr/local/bin gets ~/.local"
	@echo "  uninstall Remove what install put under $(PREFIX)"
	@echo "  clean     Remove build artifacts"

check-go:
	@if ! command -v $(GO) >/dev/null 2>&1; then \
		echo "Go compiler ($(GO)) not found."; \
		if [ -n "$${SUDO_USER:-}" ]; then \
			echo "sudo may reset PATH: make release as $$SUDO_USER, then sudo make install"; exit 1; \
		fi; \
		CMD=""; \
		if [ -f /etc/arch-release ]; then \
			CMD="sudo pacman -S go"; \
		elif [ -f /etc/debian_version ]; then \
			if command -v snap >/dev/null 2>&1; then \
				CMD="sudo snap install go --classic"; \
			fi; \
		elif [ "$$(uname)" = "FreeBSD" ]; then \
			CMD="sudo pkg install $$(sed -n 's/^go \([0-9]*\)\.\([0-9]*\).*/go\1\2/p' go.mod 2>/dev/null | grep . || echo go)"; \
		fi; \
		if [ -n "$$CMD" ]; then \
			echo "Proposed installation: $$CMD"; \
			printf "Install now? [y/N] "; \
			read yn; \
			case "$$yn" in \
				[Yy]*) $$CMD ;; \
				*) echo "Aborted. Install Go manually to continue."; exit 1 ;; \
			esac; \
		else \
			echo "Automatic installation unavailable (or apt packages outdated)."; \
			echo "Install Go $$(sed -n 's/^go //p' go.mod)+ manually:"; \
			echo "  1. Download: https://go.dev/dl/"; \
			echo "  2. Extract to /usr/local"; \
			echo "  3. Add /usr/local/go/bin to PATH"; \
			exit 1; \
		fi; \
	fi

$(BIN_DIR):
	mkdir -p $(BIN_DIR)

dev: check-go $(BIN_DIR)
	$(GO) build -race -tags "$(TAGS)" -o $(BIN_DIR)/$(BINARY) $(SRC)

release: check-go $(BIN_DIR)
	CGO_ENABLED=0 $(GO) build $(GO_BUILDFLAGS) $(GUI_GCFLAGS) -tags "$(TAGS)" -ldflags="$(GO_LDFLAGS)" -o $(BIN_DIR)/$(BINARY) $(SRC)
	@$(FONT_LICENSE)

gui: check-go $(BIN_DIR)
	CGO_ENABLED=0 $(GO) build $(GO_BUILDFLAGS) $(GUI_GCFLAGS) -tags "fm_gui $(TAGS)" -ldflags="$(GO_LDFLAGS)" -o $(BIN_DIR)/$(BINARY)-gui $(SRC)
	@$(FONT_LICENSE)

cli: check-go $(BIN_DIR)
	CGO_ENABLED=0 $(GO) build $(GO_BUILDFLAGS) -tags "fm_nogui $(TAGS)" -ldflags="$(GO_LDFLAGS)" -o $(BIN_DIR)/$(BINARY)-cli $(SRC)

run: dev
	./$(BIN_DIR)/$(BINARY)

test: check-go
	$(GO) test -race ./...

# verify is the sweep the gates name: the race suite, vet, gofmt by the
# toolchain's own gofmt, and the builds of the other targets
verify: test
	$(GO) vet ./...
	@out=$$("$$($(GO) env GOROOT)/bin/gofmt" -l .); [ -z "$$out" ] || { echo "gofmt -l:"; echo "$$out"; exit 1; }
	CGO_ENABLED=0 $(GO) build -tags fm_nogui ./...
	CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 $(GO) build -gcflags=github.com/ebitengine/purego/internal/fakecgo=-std ./...
	CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 $(GO) build -tags fm_nogui ./...

# put creates only missing directories, so an install changes no existing mode.
# BSD install makes missing parents under the umask, and a private one carried
# through sudo would hide them from every other user.
INSTALL_FUNCS = umask 022; put() { [ -d "$${3%/*}" ] || install -d -m 0755 "$${3%/*}"; install -m "$$1" "$$2" "$$3"; echo "install $$3"; }

# install puts the binaries built, the licenses and the documentation under
# PREFIX once it can write there; the docs kept for work on fm, todo.md and
# agent-notes.md, stay behind. Nothing here compiles, so a packager controls
# the build flags.
install:
	@set -eu; \
	built=; for bin in $(BINARY) $(BINARY)-gui $(BINARY)-cli; do [ ! -x $(BIN_DIR)/$$bin ] || built=yes; done; \
	[ -n "$$built" ] || { echo "nothing is built in $(BIN_DIR): make release first, as in make release install" >&2; exit 1; }; \
	d='$(DESTDIR)$(PREFIX)'; while [ ! -e "$$d" ]; do d=$$(dirname "$$d"); done; \
	[ -w "$$d" ] || { echo "no write access to $$d: sudo make install, or set PREFIX" >&2; exit 1; }; \
	if [ '$(USER_INSTALL)' = yes ] && [ '$(PREFIX)' = '$(PREFIX_DEFAULT)' ]; then \
		echo "/usr/local/bin is not writable: installing for $$(id -un) under $(PREFIX) (sudo make install: system-wide)"; fi; \
	$(INSTALL_FUNCS); dest='$(DESTDIR)$(PREFIX)'; \
	for bin in $(BINARY) $(BINARY)-gui $(BINARY)-cli; do \
		[ ! -x $(BIN_DIR)/$$bin ] || put 0755 $(BIN_DIR)/$$bin "$$dest/bin/$$bin"; \
	done; \
	put 0644 LICENSE "$$dest/share/licenses/$(BINARY)/LICENSE"; \
	[ ! -f $(BIN_DIR)/LICENSE.font ] || put 0644 $(BIN_DIR)/LICENSE.font "$$dest/share/licenses/$(BINARY)/LICENSE.font"; \
	for src in README.md doc/*.md; do case $$src in doc/todo.md|doc/agent-notes.md) continue ;; esac; \
		put 0644 "$$src" "$$dest/share/doc/$(BINARY)/$$src"; done; \
	[ -n '$(DESTDIR)' ] || case ":$$PATH:" in *':$(PREFIX)/bin:'*) ;; *) echo "note:   $(PREFIX)/bin is not on PATH" ;; esac

uninstall:
	@set -eu; dest='$(DESTDIR)$(PREFIX)'; \
	if [ '$(USER_INSTALL)' = yes ] && [ '$(PREFIX)' = '$(PREFIX_DEFAULT)' ]; then \
		echo "/usr/local/bin is not writable: uninstalling under $(PREFIX) (sudo make uninstall: system-wide)"; fi; \
	for f in bin/$(BINARY) bin/$(BINARY)-gui bin/$(BINARY)-cli share/doc/$(BINARY) share/licenses/$(BINARY); do \
		if [ -e "$$dest/$$f" ]; then rm -rf "$$dest/$$f"; echo "remove  $$dest/$$f"; fi; \
	done

clean:
	rm -rf $(BIN_DIR)
