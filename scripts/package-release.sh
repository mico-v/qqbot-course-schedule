#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/release-common.sh
source "$ROOT/scripts/release-common.sh"
[[ $# == 2 ]] || { echo '用法：bash scripts/package-release.sh vX.Y.Z 输出目录' >&2; exit 1; }
version="$1"
validate_release_version "$version"
mkdir -p "$2"
output="$(cd "$2" && pwd)"
[[ -z "$(ls -A "$output")" ]] || { echo '输出目录必须为空，避免混入旧附件' >&2; exit 1; }
cd "$ROOT"
staging="$(mktemp -d)"
trap 'rm -rf "$staging"' EXIT

python3 scripts/collect-licenses.py "$staging/licenses"
commit="$(git rev-parse HEAD)"
dirty=false
[[ -z "$(git status --porcelain)" ]] || dirty=true
for arch in amd64 arm64; do
	name="qqbot-course-schedule_${version}_linux_${arch}"
	package="$staging/$name"
	mkdir -p "$package/bin" "$package/deploy"
	CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath \
		-ldflags "-s -w -X main.version=$version" -o "$package/bin/qqbot-course-schedule" ./cmd/bot
	go version -m "$package/bin/qqbot-course-schedule" | grep -F -- "GOARCH=$arch" >/dev/null
	cp config.example.json LICENSE THIRD_PARTY_NOTICES.md README.md CONNECT.md RELEASE.md \
		ARCHITECTURE.md PLAN.md DEV-GUIDE.md CONTRIBUTING.md REFACTOR-GUIDE.md COVERAGE-AstrBot.md "$package/"
	cp deploy/README.md deploy/qqbot-course-schedule.service deploy/qqbot.caddy "$package/deploy/"
	cp -R "$staging/licenses" "$package/"
	printf 'version=%s\ncommit=%s\ndirty=%s\ntarget=linux/%s\ntoolchain=%s\n' \
		"$version" "$commit" "$dirty" "$arch" "$(go version)" >"$package/BUILD_INFO"
	tar -C "$staging" --sort=name --owner=0 --group=0 --numeric-owner \
		--mtime="@$(git show -s --format=%ct HEAD)" -cf - "$name" | gzip -n >"$output/$name.tar.gz"
done
(cd "$output" && sha256sum ./*.tar.gz >SHA256SUMS && sha256sum -c SHA256SUMS)
