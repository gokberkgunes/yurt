PREFIX = /usr/local
BINDIR = $(PREFIX)/bin
MANDIR = $(PREFIX)/share/man/man1
GO = go
# The config goes to whoever ran make, also under sudo.
CONFUSER = $(or $(SUDO_USER),$(USER))
CONFDIR = $(shell getent passwd $(CONFUSER) | cut -d: -f6)/.config/yurt

all: build

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '-s -w' -o yurt .

test:
	$(GO) vet ./...
	$(GO) test ./...

# install only copies. Build first with make.
install:
	@test -f yurt || { echo "run make first" >&2; exit 1; }
	mkdir -p $(DESTDIR)$(BINDIR) $(DESTDIR)$(MANDIR)
	cp -f yurt $(DESTDIR)$(BINDIR)/yurt
	chmod 755 $(DESTDIR)$(BINDIR)/yurt
	cp -f doc/yurt.1 $(DESTDIR)$(MANDIR)/yurt.1
	chmod 644 $(DESTDIR)$(MANDIR)/yurt.1
	install -d -m 700 -o $(CONFUSER) -g $$(id -gn $(CONFUSER)) $(CONFDIR)
	f=$(CONFDIR)/yurt.conf; test -e $$f && f=$$f.new; \
	install -m 600 -o $(CONFUSER) -g $$(id -gn $(CONFUSER)) doc/yurt.conf $$f

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/yurt $(DESTDIR)$(MANDIR)/yurt.1

clean:
	rm -f yurt

.PHONY: all build test install uninstall clean
