#!/usr/bin/env bash
set -euo pipefail

TMP=$(mktemp -d)
DPID=""
cleanup() {
  if [ -n "$DPID" ]; then
    kill "$DPID" 2>/dev/null || true
    wait "$DPID" 2>/dev/null || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT

export COMMITTIME_HOME="$TMP/home"
mkdir -p "$COMMITTIME_HOME" "$TMP/repo"

go build -o "$TMP/committime" .
go build -o "$TMP/committime-daemon" ./glass-daemon

git -C "$TMP/repo" init -q
git -C "$TMP/repo" config user.email "ci@example.com"
git -C "$TMP/repo" config user.name "CI"
echo "hello" > "$TMP/repo/README.md"
git -C "$TMP/repo" add README.md
git -C "$TMP/repo" commit -q -m "init"

"$TMP/committime-daemon" >/dev/null 2>&1 &
DPID=$!

ready=0
for _ in $(seq 1 30); do
  if curl -fsS http://127.0.0.1:3838/api/ >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.1
done

if [ "$ready" -ne 1 ]; then
  echo "daemon failed to become ready on 127.0.0.1:3838" >&2
  exit 1
fi

api_out=$(curl -fsS http://127.0.0.1:3838/api/)
echo "$api_out" | grep -q '"keeper"'

mcp_out=$(printf "%s\n" \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  "{\"jsonrpc\":\"2.0\",\"id\":3,\"method\":\"tools/call\",\"params\":{\"name\":\"timer_control\",\"arguments\":{\"action\":\"start\",\"dir\":\"$TMP/repo\",\"source\":\"ai\"}}}" \
  "{\"jsonrpc\":\"2.0\",\"id\":4,\"method\":\"tools/call\",\"params\":{\"name\":\"punch_commit\",\"arguments\":{\"duration\":\"5m\",\"source\":\"ai\",\"dir\":\"$TMP/repo\"}}}" \
  "{\"jsonrpc\":\"2.0\",\"id\":5,\"method\":\"tools/call\",\"params\":{\"name\":\"sum_commits\",\"arguments\":{\"commits\":[\"HEAD\"],\"dir\":\"$TMP/repo\"}}}" \
| "$TMP/committime" mcp)

echo "$mcp_out" | grep -q '"protocolVersion"'
echo "$mcp_out" | grep -q '"timer_status"'
echo "$mcp_out" | grep -q 'ok.*true'
echo "$mcp_out" | grep -q 'total.*5m0s'
echo "$mcp_out" | grep -q 'ai.*5m0s'

echo "E2E smoke test passed."
