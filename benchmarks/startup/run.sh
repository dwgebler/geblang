#!/usr/bin/env bash
#
# benchmarks/startup/run.sh -- process startup timings for the geblang VM.
#
# Cold runs clear the bytecode cache (`geblang cache clean`, untimed) before
# every timed run; warm runs prime the cache once and then time each run.
# Prints median / min / max wall milliseconds per case and mode.
#
# Usage:
#   benchmarks/startup/run.sh                      # all cases, cold and warm
#   benchmarks/startup/run.sh --case imports --mode cold --repeats 15
#
# Environment variables:
#   GEBLANG_BIN  path to the geblang binary (default: ./geblang at the repo root).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
BIN="${GEBLANG_BIN:-$ROOT/geblang}"

CASES=(hello imports)
REPEATS=15
SELECTED_CASE=""
MODES=(cold warm)

while [ $# -gt 0 ]; do
    case "$1" in
        --repeats) REPEATS="$2"; shift 2 ;;
        --case) SELECTED_CASE="$2"; shift 2 ;;
        --mode)
            case "$2" in
                cold|warm) MODES=("$2") ;;
                *) echo "--mode must be cold or warm" >&2; exit 2 ;;
            esac
            shift 2 ;;
        -h|--help) sed -n '3,14p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
        *) echo "unknown argument: $1" >&2; exit 2 ;;
    esac
done

if ! [[ "$REPEATS" =~ ^[0-9]+$ ]] || [ "$REPEATS" -lt 1 ]; then
    echo "--repeats must be a positive integer" >&2
    exit 2
fi
if [ ! -x "$BIN" ]; then
    echo "geblang binary not found: $BIN" >&2
    exit 2
fi

# EPOCHREALTIME avoids forking a timer process around each run.
time_run() {
    local start end out
    start="${EPOCHREALTIME/[.,]/}"
    out="$("$BIN" main.gb)"
    end="${EPOCHREALTIME/[.,]/}"
    if [ -z "$EXPECTED" ]; then
        EXPECTED="$out"
    elif [ "$out" != "$EXPECTED" ]; then
        echo "output changed between runs: '$EXPECTED' vs '$out'" >&2
        exit 1
    fi
    samples+=("$((10#$end - 10#$start))")
}

fmt_ms() {
    printf '%d.%d' "$(($1 / 1000))" "$((($1 % 1000) / 100))"
}

printf '%-8s  %-4s  %9s  %9s  %9s\n' case mode median_ms min_ms max_ms
for case_name in "${CASES[@]}"; do
    if [ -n "$SELECTED_CASE" ] && [ "$SELECTED_CASE" != "$case_name" ]; then
        continue
    fi
    cd "$SCRIPT_DIR/$case_name"
    for mode in "${MODES[@]}"; do
        EXPECTED=""
        samples=()
        if [ "$mode" = warm ]; then
            "$BIN" main.gb >/dev/null
        fi
        for ((i = 0; i < REPEATS; i++)); do
            if [ "$mode" = cold ]; then
                "$BIN" cache clean >/dev/null
            fi
            time_run
        done
        mapfile -t sorted < <(printf '%s\n' "${samples[@]}" | sort -n)
        n="${#sorted[@]}"
        if (( n % 2 == 1 )); then
            median="${sorted[$((n / 2))]}"
        else
            median=$(( (sorted[n / 2 - 1] + sorted[n / 2]) / 2 ))
        fi
        printf '%-8s  %-4s  %9s  %9s  %9s\n' "$case_name" "$mode" \
            "$(fmt_ms "$median")" "$(fmt_ms "${sorted[0]}")" "$(fmt_ms "${sorted[$((n - 1))]}")"
    done
done
