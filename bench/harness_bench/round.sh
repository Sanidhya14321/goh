#!/bin/sh
# One Harness-Bench round in separate stages, so logs are collected before
# anyone interprets them and goh is only changed after that.
#
#   round.sh collect NAME IMAGE TASKS [run_benchmark options]  run once; keep the raw logs, change nothing
#   round.sh analyse OUT NAME...                               write findings from those logs to OUT
#
# Stages 3 and 4 are for whoever improves goh: research a fix for the costliest
# finding, change goh (no task names, answers or benchmark prompts), then run
# the next round and compare with scorecard.py. Give `analyse` only the tuning
# tasks: unseen tasks are scored, not read.
set -eu
cd "$(dirname "$0")/../.."
results=$PWD/bench/results/harness-bench
stage=$1; shift
case $stage in
collect)
  name=$1 image=$2 tasks=$3; shift 3
  [ ! -e "$results/$name" ] || { echo "$results/$name exists: a round never overwrites logs" >&2; exit 2; }
  GOH_IMAGE=$image PYTHONDONTWRITEBYTECODE=1 uv run -q --project research/harness-bench \
    python bench/harness_bench/run.py --run-root "$results/$name" --tasks "$tasks" "$@"
  bench/harness_bench/clean.sh "$results/$name"
  ;;
analyse)
  out=$1; shift
  for name in "$@"; do set -- "$@" "$results/$name"; shift; done
  python3 bench/tools/diagnose.py "$@" > "$out"
  ;;
*) echo "unknown stage: $stage" >&2; exit 2 ;;
esac
