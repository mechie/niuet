# Run `make check` before a PR. CI runs these same targets
# (.github/workflows/ci.yml), so keep commands here rather than in the
# workflow.

# The tools' versions are in tools/go.mod (go get -tool there to bump one).
# `go tool` builds them with that module's Go and keeps the binaries.
TOOL = go tool -modfile="$(CURDIR)/tools/go.mod"
STATICCHECK = $(TOOL) staticcheck
GOVULNCHECK = $(TOOL) govulncheck
ACTIONLINT = $(TOOL) actionlint
# In a module of its own: it needs older versions of what the others use.
GITLEAKS = go tool -modfile="$(CURDIR)/tools/gitleaks/go.mod" gitleaks
# Only the linters .golangci.yml names: what staticcheck and gosec miss.
GOLANGCI = $(TOOL) golangci-lint

# JUNIT=<file> also writes the run as a JUnit report (CI's test analytics).
GOTEST = $(if $(JUNIT),$(TOOL) gotestsum --format standard-quiet --junitfile "$(JUNIT)" --,go test)

# Rules off: G104 flags deferred Closes and ResponseWriter writes, G304
# any file opened by name (here, the operator's flags; G703 still traces
# request paths). Any other finding needs a "#nosec G### -- why" on its
# line. gosec walks every folder itself rather than following Go's
# ./..., so it skips dot folders as Go does (git worktrees under
# .claude/, say). -exclude-dir is a regexp matched anywhere in a
# folder's path, hence the anchor.
GOSEC = $(TOOL) gosec -quiet \
	-exclude-dir='(^|/)\.[^./]' \
	-exclude=G104,G304 \
	-nosec-require-rules -nosec-require-justification

# The driver's SQLite is C translated to Go (go-sqlite3-wasm): -race would
# instrument every memory access inside SQLite and make the tests far
# slower. Our code and the driver's Go wrapper stay instrumented.
RACE = -race -gcflags='github.com/ncruces/go-sqlite3-wasm/...=-race=false'

.PHONY: site site-test check lint test vuln secrets e2e e2e-lint e2e-vuln e2e-test chrome cover qa demo fuzz fuzz-targets mutate mutate-targets dist release

check: lint test vuln

# No tracked file over 1 MB: a build output or dump swept in with the
# sources. gofmt takes the files git knows or would add: given a folder, it
# goes into the worktrees under .claude/ too.
lint:
	@out=$$(git ls-files -z | xargs -0 du -k | awk '$$1 > 1024') && test -z "$$out" || { echo "over 1 MB: $$out" >&2; exit 1; }
	@out=$$(git ls-files -z --cached --others --exclude-standard '*.go' | xargs -0 gofmt -l) && test -z "$$out" || { echo "gofmt: $$out" >&2; exit 1; }
	go mod tidy -diff
	cd tools && go mod tidy -diff
	cd tools/gitleaks && go mod tidy -diff
	go vet ./...
	GOOS=js GOARCH=wasm go vet ./cmd/niuet-wasm
	$(STATICCHECK) ./...
	$(GOSEC) ./...
	$(GOLANGCI) run ./...
	$(ACTIONLINT)

test:
	$(GOTEST) $(RACE) ./...

vuln:
	$(GOVULNCHECK) ./...

# Looks for secrets in every commit, or in those after the commit SINCE.
# gitleaks passes on a range git refuses, so SINCE is checked first. -m
# shows what a merge itself changed, which git log leaves out; the other two
# are what gitleaks looks at when it isn't told.
secrets:
	$(if $(SINCE),git rev-parse --verify "$(SINCE)^{commit}" >/dev/null)
	$(GITLEAKS) git --redact --no-banner --verbose --log-opts="-m $(if $(SINCE),$(SINCE)..HEAD,--full-history --all)"

# Fuzzing: every Fuzz* test in turn, for FUZZTIME each, or the one
# FUZZ names as its folder/name (internal/fuzzy/FuzzFromParts). Nightly,
# .github/workflows/fuzz.yml runs each target of fuzz-targets in its own
# job. make test already runs their seeds and every failing input saved
# under a package's testdata/fuzz/; commit those. Each input that reaches
# new code is made shorter in 20 tries at most: for a count of seconds, a
# slow target does little else.
FUZZTIME ?= 1m
FUZZ ?=
export FUZZTIME FUZZ
fuzz-targets:
	@for dir in $$(grep -rl --include='*_test.go' '^func Fuzz' internal cmd | xargs -n1 dirname | sort -u); do \
		grep -ho '^func Fuzz[A-Za-z0-9_]*' $$dir/*_test.go | cut -c6- | sed "s|^|$$dir/|"; \
	done

fuzz:
	@targets="$$($(MAKE) -s fuzz-targets | grep -x -- "$${FUZZ:-.*}")" || { echo "no fuzz target is called $$FUZZ" >&2; exit 1; }; \
	for target in $$targets; do \
		echo "$$target"; \
		go test ./$$(dirname $$target) -run '^$$' -fuzz "^$$(basename $$target)$$" -fuzztime "$$FUZZTIME" -fuzzminimizetime 20x || exit 1; \
	done

# Mutation testing (gremlins): small changes (mutants) to the code of
# the packages MUTATE lists, each run against their tests. One the tests
# still pass with is a change no test notices: LIVED, with its line. Weekly,
# .github/workflows/mutation.yml runs each in its own job and only
# reports. MUTATE_MEMORY ends a mutant that loops forever before it fills
# the machine, and MUTATE_WORKERS is how many run at once.
MUTATE_MEMORY ?= 1G
MUTATE_WORKERS ?= 2
MUTATE ?= cmd/niuet internal/backup internal/cooking internal/db internal/demosite internal/export internal/fuzzy internal/health internal/house internal/i18n internal/lists internal/notes internal/photos internal/web internal/words
mutate-targets:
	@for pkg in $(MUTATE); do echo $$pkg; done

mutate:
	@for pkg in $(MUTATE); do \
		echo "$$pkg"; \
		$(TOOL) gremlins unleash --workers $(MUTATE_WORKERS) --test-memory-limit $(MUTATE_MEMORY) --output-statuses le ./$$pkg || exit 1; \
	done

# The browser tests (e2e/, its own module): what CI's e2e job runs.
e2e: e2e-lint e2e-vuln e2e-test

e2e-lint:
	cd e2e && go mod tidy -diff
	cd e2e && go vet ./...
	cd e2e && go vet -tags site ./site
	cd e2e && $(STATICCHECK) ./...
	cd e2e && $(GOLANGCI) run ./...

e2e-vuln:
	cd e2e && $(GOVULNCHECK) ./...

# -count=1: the tests build the app in a subprocess, which Go's test cache
# doesn't track, so a cached pass could hide a change to the app.
# -parallel 8: the tests spend much of their time waiting on Chrome and
# the app, so twice as many as CI's cores keep them busy.
e2e-test: chrome
	cd e2e && $(GOTEST) -count=1 -parallel 8 ./...

# The pinned Chrome the e2e tests use; does nothing once it's downloaded.
chrome:
	sh e2e/getchrome.sh

# Visual review: the e2e tour (e2e/tour_test.go) on the demo house, saving
# screenshots of every page in each setup, and report.txt (small tap
# targets and the rest), to QA_SHOTS, even when the tour fails.
QA_SHOTS ?= qa-shots
override QA_SHOTS := $(if $(filter /%,$(firstword $(QA_SHOTS))),$(QA_SHOTS),$(CURDIR)/$(QA_SHOTS))
qa: chrome
	cd e2e && NIUET_QA_SHOTS="$(QA_SHOTS)" go test -count=1 -run '^TestTour' ./...

# Try the app on the demo house (internal/demo) at http://127.0.0.1:8080.
# Ctrl-C stops it and forgets the house. `make demo LONG=1` makes every
# name, title and text in it long.
demo:
	go run ./cmd/niuet-demo -serve 127.0.0.1:8080 $(if $(LONG),-long)

# The demo site (site/, internal/demosite): the app built for the browser,
# run by a service worker on the demo house, into _site/ for GitHub Pages.
# site-test drives it in Chrome.
site:
	rm -rf _site
	GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w -X main.version=$(VERSION)' -o _site/demo/niuet.wasm ./cmd/niuet-wasm
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" _site/demo/
	go run ./cmd/niuet-demo -site _site

site-test: chrome site
	cd e2e && go test -tags site -count=1 ./site

# Coverage of the unit tests and the browser tests together, and each
# package's share: writes COVER/index.html (open it) and
# COVER/profile.txt. A map of what nothing runs, not a target to chase.
# COVER may be given relative: it's made absolute (not with abspath,
# which splits a path with spaces).
COVER ?= coverage
override COVER := $(if $(filter /%,$(firstword $(COVER))),$(COVER),$(CURDIR)/$(COVER))
cover: chrome
	mkdir -p "$(COVER)"
	go test -count=1 -coverpkg=./... -coverprofile="$(COVER)/unit.txt" ./...
	cd e2e && NIUET_E2E_COVER="$(COVER)/e2e.txt" go test -count=1 ./...
	cat "$(COVER)/unit.txt" > "$(COVER)/profile.txt" && tail -n +2 "$(COVER)/e2e.txt" >> "$(COVER)/profile.txt"
	go tool cover -html="$(COVER)/profile.txt" -o "$(COVER)/index.html"
	@awk -f e2e/coverpkgs.awk "$(COVER)/profile.txt" | sort -n
	@go tool cover -func="$(COVER)/profile.txt" | tail -1

# Release binaries for the image's platforms, archived with their
# checksums into dist/: what CI attaches to a v* tag's release.
VERSION ?= dev
dist:
	rm -rf dist && mkdir dist
	for p in linux/amd64 linux/arm64; do \
		dir=niuet_$(VERSION)_$$(echo $$p | tr / _); \
		CGO_ENABLED=0 GOOS=$${p%/*} GOARCH=$${p#*/} go build -trimpath \
			-ldflags='-s -w -X main.version=$(VERSION)' -o dist/$$dir/niuet ./cmd/niuet || exit 1; \
		cp LICENSE README.md dist/$$dir/ || exit 1; \
		tar -C dist -czf dist/$$dir.tar.gz $$dir || exit 1; \
	done
	cd dist && sha256sum *.tar.gz > SHA256SUMS

# Cuts release V=<x.y.z> from a green branch: bumps the examples in a PR,
# merges it and pushes the tag CI publishes (tools/release.sh;
# docs/development.md, "Releasing"). FROM=, DRY_RUN=1 and YES=1 pass through.
release:
	sh tools/release.sh '$(V)'
