#!/bin/bash
set -euo pipefail

rpc_pids=()
api_pid=""

shutdown() {
    trap '' TERM INT
    # 等待 API 处理完在途请求，再停止其依赖的 RPC。
    if [[ -n "$api_pid" ]]; then
        kill -TERM "$api_pid" 2>/dev/null || true
        wait "$api_pid" || true
    fi
    local pid
    for pid in "${rpc_pids[@]}"; do
        kill -TERM "$pid" 2>/dev/null || true
    done
    for pid in "${rpc_pids[@]}"; do
        wait "$pid" || true
    done
    exit "$1"
}
trap 'shutdown 0' TERM INT

./assignment &
rpc_pids+=("$!")
./comment &
rpc_pids+=("$!")
./submission &
rpc_pids+=("$!")
./task &
api_pid=$!

# 任一必选进程退出（包括退出码 0）均需重启整个容器。
if (( BASH_VERSINFO[0] > 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] >= 3) )); then
    wait -n || true
else
    # 本地 Bash 3.2 没有 wait -n。
    while true; do
        for pid in "$api_pid" "${rpc_pids[@]}"; do
            kill -0 "$pid" 2>/dev/null || break 2
        done
        sleep 0.1
    done
fi
shutdown 1
