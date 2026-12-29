#!/usr/bin/env bash
# 覆盖率门禁：跑全部测试，按包对比 scripts/coverage-baseline.txt 的最低覆盖率。
# 用法：bash scripts/coverage-gate.sh [--race] [--print]
#   --race   Linux/CI 使用 -race（需 CGO + gcc）
#   --print  只打印实测覆盖率，不做基线比较（输出供人工更新基线参考，不会写入基线文件）
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

# 找到 go 才能跑测试：
# - GH_PROXY_GO_BIN 由本地入口（task.ps1）传入，适用于 Windows 上的 Git-Bash；
# - 常见安装位置兜底，适用于 WSL（Go 装在 /usr/local/go/bin，非登录 shell 不在 PATH）。
if [ -n "${GH_PROXY_GO_BIN:-}" ]; then
  PATH="$GH_PROXY_GO_BIN:$PATH"
  export PATH
fi
if ! command -v go >/dev/null 2>&1; then
  for d in /usr/local/go/bin /usr/lib/go/bin "$HOME/go/bin"; do
    if [ -x "$d/go" ]; then
      PATH="$d:$PATH"
      export PATH
      break
    fi
  done
fi
if ! command -v go >/dev/null 2>&1; then
  echo "找不到 go：请安装 Go 并确保它在 PATH 中" >&2
  exit 1
fi

RACE=0
PRINT_ONLY=0
for arg in "$@"; do
  case "$arg" in
    --race) RACE=1 ;;
    --print) PRINT_ONLY=1 ;;
    *) echo "未知参数: $arg" >&2; exit 2 ;;
  esac
done

BASELINE="${COVERAGE_BASELINE:-scripts/coverage-baseline.txt}"
# 每次用独立临时文件（当前目录相对路径，Windows 原生 go.exe 也能写）：
# 既不覆盖/删除用户已有的 coverage.out，也避免两次并发执行互相踩踏。
PROFILE="$(mktemp coverage-gate.XXXXXX.out)"
trap 'rm -f "$PROFILE"' EXIT

TEST_ARGS=(-count=1 -covermode=atomic -coverprofile="$PROFILE" ./...)
if [ "$RACE" = 1 ]; then
  TEST_ARGS=(-race "${TEST_ARGS[@]}")
fi

echo "==> go test ${TEST_ARGS[*]}"
go test "${TEST_ARGS[@]}"

SUMMARY="$(awk '
  NR==1 && $1=="mode:" { next }
  {
    split($1, a, ":"); file=a[1];
    pkg=file; sub(/\/[^\/]+$/, "", pkg);
    total[pkg]+=$2;
    if ($3+0>0) covered[pkg]+=$2;
    allTotal+=$2;
    if ($3+0>0) allCovered+=$2;
  }
  END {
    for (p in total) printf "%s %.4f\n", p, 100*covered[p]/total[p];
    printf "total %.4f\n", (allTotal ? 100*allCovered/allTotal : 0);
  }' "$PROFILE" | sort)"

echo "==> 实测覆盖率（语句）"
echo "$SUMMARY" | awk '{printf "  %-32s %6.2f%%\n", $1, $2}'

if [ "$PRINT_ONLY" = 1 ]; then
  exit 0
fi

if [ ! -f "$BASELINE" ]; then
  echo "缺少基线文件: $BASELINE（先跑 --print 生成）" >&2
  exit 1
fi

FAILED=0
# 基线必须显式包含 total 总体覆盖率条目：正向 while 只遍历已有行，
# 若删掉 total 整行而下面只反向检查普通包，总体门禁会被静默绕过。
if ! awk '$1 == "total" {found=1} END {exit !found}' "$BASELINE"; then
  echo "FAIL: 基线缺少 total 总体覆盖率条目"
  FAILED=1
fi
# || [ -n "${pkg:-}" ] 处理基线最后一行缺少换行符的情况：
# read 在 EOF 时若已读到内容会返回非 0，不加此条件会静默漏掉最后一行（恰好是 total）。
while read -r pkg min || [ -n "${pkg:-}" ]; do
  [ -z "${pkg:-}" ] && continue
  case "$pkg" in \#*) continue ;; esac
  if ! printf '%s' "${min:-}" | grep -Eq '^[0-9]+(\.[0-9]+)?$'; then
    echo "FAIL: 基线条目 $pkg 的阈值无效: '${min:-}'"
    FAILED=1
    continue
  fi
  measured="$(echo "$SUMMARY" | awk -v p="$pkg" '$1==p {print $2}')"
  if [ -z "$measured" ]; then
    echo "FAIL: 包 $pkg 在覆盖率输出中不存在（基线要求 >= $min%）"
    FAILED=1
    continue
  fi
  if awk -v m="$measured" -v b="$min" 'BEGIN{exit !(m+0 < b+0)}'; then
    printf 'FAIL: %-32s 实测 %.4f%% < 基线 %.4f%%\n' "$pkg" "$measured" "$min"
    FAILED=1
  else
    printf 'PASS: %-32s 实测 %.4f%% >= 基线 %.4f%%\n' "$pkg" "$measured" "$min"
  fi
done < "$BASELINE"

# 新增的包必须显式登记基线阈值, 否则一律 fail-closed:
# 未登记的包不参与逐包比对, 只会被 total 间接影响, 容易漏掉。
for pkg_key in $(echo "$SUMMARY" | awk '$1 != "total" {print $1}'); do
  if ! awk -v p="$pkg_key" '$1 == p {found=1} END {exit !found}' "$BASELINE"; then
    echo "FAIL: 包 $pkg_key 没有覆盖率基线条目, 请显式登记阈值"
    FAILED=1
  fi
done

if [ "$FAILED" != 0 ]; then
  echo "覆盖率门禁失败：覆盖率低于基线（测试被删减或新增未测试代码）" >&2
  exit 1
fi
echo "覆盖率门禁通过"
