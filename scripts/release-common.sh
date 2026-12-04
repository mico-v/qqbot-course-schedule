#!/usr/bin/env bash
# Shared version contract for local packaging and tag validation.
validate_release_version() {
	local number='(0|[1-9][0-9]*)'
	local pattern="^v${number}\\.${number}\\.${number}(-(alpha|beta|rc)\\.[1-9][0-9]*)?$"
	if [[ ! "${1:-}" =~ $pattern ]]; then
		printf '无效版本：%s；应为 vX.Y.Z 或 vX.Y.Z-{alpha,beta,rc}.N\n' "${1:-}" >&2
		return 1
	fi
}
