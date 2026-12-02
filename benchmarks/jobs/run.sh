#!/usr/bin/env bash
set -euo pipefail
repo_root=$(cd "$(dirname "$0")/../.." && pwd)
bench_dir=$(mktemp -d /tmp/geblang-worker-bench.XXXXXX)
trap 'rm -rf "$bench_dir"' EXIT
baseline_ref=${BASELINE_REF:-77b64906}
git -C "$repo_root" show "$baseline_ref:gebweb/src/jobs.gb" | sed 's/^module gebweb.jobs;/module legacy_jobs;/' > "$bench_dir/legacy_jobs.gb"
printf 'name: worker_benchmark\nsource: .\ndependencies:\n  gebweb:\n    path: %s/gebweb\n' "$repo_root" > "$bench_dir/geblang.yaml"
cp "$repo_root/benchmarks/jobs/worker.gb.in" "$bench_dir/bench.gb"
cd "$bench_dir"
for runtime in --vm-strict --disable-vm; do
    for delay in 0 20; do
        for repeat in 1 2 3; do
            printf '%s delay=%s run=%s\n' "$runtime" "$delay" "$repeat"
            "$repo_root/geblang" "$runtime" bench.gb "$delay"
        done
    done
done
