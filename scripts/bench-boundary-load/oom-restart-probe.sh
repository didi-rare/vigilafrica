#!/usr/bin/env bash
# Does `restart: unless-stopped` restart a container the kernel OOM-killed?
# (feature-continental-coverage spec §2, memory limit; proposal P13)
#
# Starts a throwaway container with the API services' restart policy and a
# 32 MiB limit with no swap, which allocates past the limit, waits for two
# restarts (or 60 s), then prints its restart count and Docker's events for
# it. Two `oom` and `die` events with a `start` after each mean the policy
# restarts after an OOM kill. The container is removed afterwards.
#
#   scripts/bench-boundary-load/oom-restart-probe.sh [IMAGE]
#
# IMAGE needs sh, head and tail (default nginx:alpine). FOR A LOCAL MACHINE.
set -euo pipefail
export MSYS_NO_PATHCONV=1

IMAGE="${1:-nginx:alpine}"
NAME="vigil-oom-probe-$(date +%s)"
since="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
trap 'docker rm -f "$NAME" >/dev/null 2>&1 || true' EXIT

echo "# oom-restart-probe: image $IMAGE; docker $(docker version --format '{{.Server.Version}}'); $(date -u +%Y-%m-%dT%H:%MZ)"
# tail buffers input with no newline, so it holds the 200 MB in memory.
docker run -d --name "$NAME" --restart unless-stopped --memory 32m --memory-swap 32m "$IMAGE" \
  sh -c 'sleep 2; head -c 200000000 /dev/zero | tail > /dev/null' >/dev/null
for _ in $(seq 1 30); do
  sleep 2
  [ "$(docker inspect -f '{{.RestartCount}}' "$NAME")" -ge 2 ] && break
done
docker inspect -f 'restart_policy={{.HostConfig.RestartPolicy.Name}} memory_limit_bytes={{.HostConfig.Memory}} restart_count={{.RestartCount}}' "$NAME"
echo "events (action count):"
docker events --since "$since" --until "$(date -u +%Y-%m-%dT%H:%M:%SZ)" --filter "container=$NAME" --format '{{.Action}}' \
  | sort | uniq -c
