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

.PHONY: check lint test vuln secrets cover mutate mutate-targets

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

# Mutation testing (gremlins): small changes (mutants) to the code of
# the packages MUTATE lists, each run against their tests. One the tests
# still pass with is a change no test notices: LIVED, with its line. Weekly,
# .github/workflows/mutation.yml runs each in its own job and only
# reports. MUTATE_MEMORY ends a mutant that loops forever before it fills
# the machine, and MUTATE_WORKERS is how many run at once.
MUTATE_MEMORY ?= 1G
MUTATE_WORKERS ?= 2
MUTATE ?= cmd/niuet internal/backup internal/db internal/fuzzy internal/health internal/house internal/i18n internal/web
mutate-targets:
	@for pkg in $(MUTATE); do echo $$pkg; done

mutate:
	@for pkg in $(MUTATE); do \
		echo "$$pkg"; \
		$(TOOL) gremlins unleash --workers $(MUTATE_WORKERS) --test-memory-limit $(MUTATE_MEMORY) --output-statuses le ./$$pkg || exit 1; \
	done

# Coverage of the tests: writes COVER/index.html (open it) and
# COVER/profile.txt. A map of what nothing runs, not a target to chase.
# COVER may be given relative: it's made absolute (not with abspath,
# which splits a path with spaces).
COVER ?= coverage
override COVER := $(if $(filter /%,$(firstword $(COVER))),$(COVER),$(CURDIR)/$(COVER))
cover:
	mkdir -p "$(COVER)"
	go test -count=1 -coverpkg=./... -coverprofile="$(COVER)/profile.txt" ./...
	go tool cover -html="$(COVER)/profile.txt" -o "$(COVER)/index.html"
	@go tool cover -func="$(COVER)/profile.txt" | tail -1
