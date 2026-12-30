BINDIR ?= $(HOME)/.local/bin
LDFLAGS := -X main.sourceDir=$(CURDIR)

.PHONY: build install uninstall test

build:
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/qwer .

# rm first so an old symlink at $(BINDIR)/qwer is replaced, not written through.
install: build
	mkdir -p $(BINDIR)
	rm -f $(BINDIR)/qwer
	cp bin/qwer $(BINDIR)/qwer
	@echo "installed $(BINDIR)/qwer"

uninstall:
	rm -f $(BINDIR)/qwer

test: build
	go vet ./...
	go test ./...
	QWER_BIN=$(CURDIR)/bin/qwer bash tests/test.sh
