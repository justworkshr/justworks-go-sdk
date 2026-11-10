VERSION ?=
COMMIT ?=
RELEASE_DIR ?= $(CURDIR)/dist/$(VERSION)
SIGN ?= false
export VERSION COMMIT RELEASE_DIR SIGN

.PHONY: release-check release verify-release

# Read-only checks; downloads and verifies the exact successful main CI candidate.
release-check:
	./scripts/release.sh check

# Publishes an immutable annotated tag and GitHub release using your GitHub access.
release:
	./scripts/release.sh publish

# Recheck installation independently (also useful after transient proxy delays).
verify-release:
	./scripts/verify-release.sh
