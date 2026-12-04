#!/usr/bin/env bash
#
# Check the architecture boundaries documented in ARCHITECTURE.md.
#
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

fail() {
	printf 'ERROR: %b\n' "$*" >&2
	exit 1
}

schedule_deps="$(go list -deps ./internal/schedule)"
if grep -qE 'gin-gonic|modernc.org/sqlite|fogleman/gg|robfig/cron' <<<"$schedule_deps"; then
	fail "架构边界违规：schedule 必须保持纯领域内核"
fi
if grep -qE '^github.com/mico-v/qqbot-course-schedule/internal/(admin|qqapi|render|store)$' <<<"$schedule_deps"; then
	fail "架构边界违规：schedule 不得依赖 admin、QQ API、渲染或存储适配器"
fi

admin_deps="$(go list -deps ./internal/admin)"
if grep -qE 'gin-gonic|modernc.org/sqlite|fogleman/gg|robfig/cron' <<<"$admin_deps"; then
	fail "架构边界违规：admin 不得依赖 HTTP、SQLite 或渲染实现"
fi
if grep -qE '^github.com/mico-v/qqbot-course-schedule/internal/(store|render)$' <<<"$admin_deps"; then
	fail "架构边界违规：admin 只能依赖应用端口，不得依赖存储或渲染适配器"
fi

# One go list call returns "pkg dep dep ..." per package. The old per-package
# loop ran `go list -deps` 11 times and dominated this script's runtime.
while read -r pkg deps; do
	if [[ "$pkg" == "github.com/mico-v/qqbot-course-schedule/internal/app" ]]; then
		continue
	fi
	if [[ " $deps " == *"gin-gonic"* && " $deps " == *" modernc.org/sqlite "* ]]; then
		fail "架构边界违规：$pkg 同时依赖 gin 与 sqlite"
	fi
done < <(go list -f '{{.ImportPath}} {{join .Deps " "}}' ./internal/...)

server_deps="$(go list -deps ./internal/server)"
if grep -qE '^github.com/mico-v/qqbot-course-schedule/internal/(webhook|store)$' <<<"$server_deps"; then
	fail "架构边界违规：server 不得依赖 webhook 或 store"
fi
if ! grep -q 'internal/admin' <<<"$server_deps"; then
	fail "架构边界违规：server 的管理台路由必须依赖 internal/admin"
fi

stale_admin_methods="$(grep -rnE '^func \(s \*Service\) (ScopeSummaries|PageSchedule|SavePageSchedule|CreateMemberSchedules|WebMemberICS|WebDayOverrides|SetWebDayOverride|DeleteWebDayOverride|PendingMembers|ExportBackup|ImportBackup)\b' --include='*.go' internal/schedule || true)"
[[ -z "$stale_admin_methods" ]] || fail "重构边界违规：管理台方法仍留在 schedule：\n$stale_admin_methods"

stale_admin_types="$(grep -rnE '^type (ScopeSummary|ScopeMemberSummary|WebEvent|PageSchedule|WebEventInput|SavePagePayload|SavePageResult|NewMember|WebDayOverride|BackupFile|BackupMember|ImportResult)\b' --include='*.go' internal/schedule || true)"
[[ -z "$stale_admin_types" ]] || fail "重构边界违规：管理台 DTO 仍留在 schedule：\n$stale_admin_types"

bot_imports="$(grep -rl 'internal/store' --include='*.go' --exclude='*_test.go' internal/bot || true)"
[[ -z "$bot_imports" ]] || fail "架构边界违规：bot 非测试代码不得 import store：\n$bot_imports"

cmd_imports="$(go list -f '{{join .Imports " "}}' ./cmd/...)"
if grep -q 'internal/store' <<<"$cmd_imports"; then
	fail "架构边界违规：cmd 只能调用 app，不得直接依赖 store"
fi

test_deps="$(go list -deps ./internal/... | grep '/tests' || true)"
[[ -z "$test_deps" ]] || fail "架构边界违规：生产代码不得 import tests：\n$test_deps"

ordinary_internal_tests="$(find internal -name '*_test.go' ! -name '*_whitebox_test.go' -print)"
[[ -z "$ordinary_internal_tests" ]] || fail "测试目录违规：源码目录只允许 *_whitebox_test.go：\n$ordinary_internal_tests"

stale_messages="$(grep -rnE '&Message\{|bot\.Message' --include='*.go' internal cmd || true)"
[[ -z "$stale_messages" ]] || fail "重构边界违规：Message 已拆分:\n$stale_messages"

raw_kv="$(grep -rnE '\.Store\.(Get|Set|List|Delete)KV' --include='*.go' internal/bot || true)"
[[ -z "$raw_kv" ]] || fail "重构边界违规：bot 不得直接访问裸 KV:\n$raw_kv"

go run ./scripts/check-ports.go

printf '架构边界检查通过\n'
