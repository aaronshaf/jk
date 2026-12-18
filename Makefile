GOLANGCI_LINT_VERSION ?= v2.15.0
GOLANGCI_LINT ?= $(shell command -v golangci-lint || echo "$$(go env GOPATH)/bin/golangci-lint")

.PHONY: tools build install test test-race cover fuzz jenkins-build-image jenkins-up jenkins-down integration-jenkins lint validate verify clean

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/aaronshaf/jk/internal/cli.Version=$(VERSION)
JENKINS_BASE_IMAGE ?= jenkins/jenkins:lts-jdk21
JENKINS_PORT ?= 18081
JENKINS_PORTLESS ?= 0
FUZZ_TIME ?= 2s
MIN_COV ?= 100.0

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o jk ./cmd/jk

install:
	CGO_ENABLED=0 go install -trimpath -ldflags "$(LDFLAGS)" ./cmd/jk

test:
	env -u JENKINS_URL -u JENKINS_USERNAME -u JENKINS_API_TOKEN -u JK_PROFILE go test -count=1 ./...

test-race:
	env -u JENKINS_URL -u JENKINS_USERNAME -u JENKINS_API_TOKEN -u JK_PROFILE go test -race -count=1 ./...

cover:
	@set -eu; \
	trap 'rm -f coverage.out' EXIT; \
	prod_pkgs=$$(go list ./... | grep -v -E '/internal/fakejenkins$$'); \
	env -u JENKINS_URL -u JENKINS_USERNAME -u JENKINS_API_TOKEN -u JK_PROFILE go test -count=1 -coverprofile=coverage.out $$prod_pkgs; \
	missing=0; \
	for pkg in $$prod_pkgs; do \
		if ! awk -v p="$${pkg}/" 'index($$0, p)==1 {f=1; exit} END {exit !f}' coverage.out; then \
			echo "FAIL: package $${pkg} has no coverage data"; \
			missing=1; \
		fi; \
	done; \
	if [ "$$missing" -ne 0 ]; then exit 1; fi; \
	total=$$(go tool cover -func=coverage.out | awk '/^total:/ {gsub(/%/,"",$$3); print $$3}'); \
	uncovered=$$(awk 'NR>1 && $$3==0 && $$2>0 {u+=$$2} END {print u+0}' coverage.out); \
	echo "Total statement coverage: $${total}% (minimum: $(MIN_COV)%, uncovered statements: $${uncovered})"; \
	if awk -v t="$$total" -v m="$(MIN_COV)" -v u="$$uncovered" 'BEGIN { exit !(t+0 < m+0 || (m+0 >= 100.0 && u+0 > 0)) }'; then \
		echo "FAIL: coverage $${total}% with $${uncovered} uncovered statement(s) fails $(MIN_COV)% gate"; \
		awk 'NR>1 && $$3==0 && $$2>0 {print "  " $$1 " (" $$2 " stmt)"}' coverage.out; \
		exit 1; \
	fi

fuzz:
	env -u JENKINS_URL -u JENKINS_USERNAME -u JENKINS_API_TOKEN go test -run='^$$' -fuzz=FuzzParseLocator -fuzztime=$(FUZZ_TIME) ./internal/jenkins
	env -u JENKINS_URL -u JENKINS_USERNAME -u JENKINS_API_TOKEN go test -run='^$$' -fuzz=FuzzParseNodeURL -fuzztime=$(FUZZ_TIME) ./internal/jenkins
	env -u JENKINS_URL -u JENKINS_USERNAME -u JENKINS_API_TOKEN go test -run='^$$' -fuzz=FuzzEscapeXML -fuzztime=$(FUZZ_TIME) ./internal/output

jenkins-build-image:
	JENKINS_BASE_IMAGE="$(JENKINS_BASE_IMAGE)" ./scripts/local-jenkins.sh build-image

jenkins-up:
	JENKINS_BASE_IMAGE="$(JENKINS_BASE_IMAGE)" JENKINS_PORT="$(JENKINS_PORT)" JENKINS_PORTLESS="$(JENKINS_PORTLESS)" ./scripts/local-jenkins.sh up

jenkins-down:
	JENKINS_PORT="$(JENKINS_PORT)" ./scripts/local-jenkins.sh down

integration-jenkins:
	@trap 'JENKINS_PORT="$(JENKINS_PORT)" ./scripts/local-jenkins.sh down' EXIT; \
	trap 'exit 130' INT; \
	trap 'exit 143' TERM; \
	JENKINS_BASE_IMAGE="$(JENKINS_BASE_IMAGE)" JENKINS_PORT="$(JENKINS_PORT)" JENKINS_PORTLESS="$(JENKINS_PORTLESS)" ./scripts/local-jenkins.sh up && \
	eval "$$(JENKINS_PORT="$(JENKINS_PORT)" ./scripts/local-jenkins.sh env)" && \
	env -u JENKINS_URL -u JENKINS_USERNAME -u JENKINS_API_TOKEN -u JK_PROFILE go test -tags=integration -race -count=1 -v -run='TestLocalJenkins' ./internal/cli

lint:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go mod tidy -diff
	go vet ./...
	go vet -tags=integration ./...
	go test -tags=integration -c -o /dev/null ./internal/cli
	@test -x "$(GOLANGCI_LINT)" || { echo "golangci-lint not found; run: make tools"; exit 1; }
	$(GOLANGCI_LINT) run

tools:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

validate: verify

verify: lint test-race cover fuzz
	for target in darwin/arm64 linux/arm64 windows/amd64; do \
		GOOS=$${target%/*} GOARCH=$${target#*/} CGO_ENABLED=0 go build -o /dev/null ./cmd/jk || exit 1; \
	done

clean:
	rm -f jk coverage.out
