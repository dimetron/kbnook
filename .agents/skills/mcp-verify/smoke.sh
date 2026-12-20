#!/bin/sh
# Drive an MCP stdio server through initialize, tools/list and an optional tools/call.
#
#   smoke.sh <server-binary>
#   smoke.sh <server-binary> <tool-name> [json-arguments]
#   smoke.sh <server-binary> <server-flag>... -- [<tool-name> [json-arguments]]
#
# Prints the server's stdout: one JSON-RPC response per line. Server stderr passes through.
set -eu

[ $# -ge 1 ] || { echo "usage: smoke.sh <server-binary> [server-flags... --] [tool [json-args]]" >&2; exit 2; }
bin=$1
shift

# Everything before "--" is a server flag; without "--" there are no server flags.
has_sep=0
for a in "$@"; do [ "$a" = "--" ] && has_sep=1; done

n=$#
if [ "$has_sep" = 1 ]; then
  while [ "$1" != "--" ]; do
    set -- "$@" "$1"
    shift
    n=$((n - 1))
  done
  shift
  n=$((n - 1))
  # "$@" is now: <tool args (n)> <server flags>
  tool=""
  args="{}"
  if [ "$n" -ge 1 ]; then tool=$1; shift; n=$((n - 1)); fi
  if [ "$n" -ge 1 ]; then args=$1; shift; fi
else
  tool=${1:-}
  args=${2:-"{}"}
  set --
fi

{
  printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}'
  printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}'
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
  if [ -n "$tool" ]; then
    printf '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"%s","arguments":%s}}\n' "$tool" "$args"
  fi
  # Hold stdin open long enough for the last response to be written.
  sleep 1
} | "$bin" "$@"
