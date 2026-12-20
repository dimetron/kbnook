# kbnook as the memory of kagent Agents

Two files: `kbnook.yaml` runs the server in a cluster, `agent.yaml` gives a [kagent](https://kagent.dev) Agent a notebook that outlives its Sessions.

Written for kagent v1.1 (API `api.kagent.dev/v1alpha3`).

## Install

```sh
kubectl create namespace kbnook
TOKEN="$(openssl rand -hex 32)"
kubectl -n kbnook create secret generic kbnook-token --from-literal=token="$TOKEN"
kubectl -n kagent create secret generic kbnook-token --from-literal=authorization="Bearer $TOKEN"

kubectl apply -f kbnook.yaml
kubectl -n kbnook rollout status deploy/kbnook

kubectl apply -f agent.yaml
```

In `agent.yaml`, set `harnessRef` and `modelConfig` to names your kagent has: `kubectl -n kagent get harness,modelconfig`.

## Check

```sh
kubectl -n kagent get remotemcpserver kbnook -o jsonpath='{.status.conditions[0].message}{"\n"}'
# Discovered 10 MCP tools
kubectl -n kagent get agent memory-example
```

Then tell the Agent a fact in one Session and ask for it in another. The second answer names the note it came from.

## What the pieces do

| Object | Purpose |
|---|---|
| Deployment and Service `kbnook` | the server on Streamable HTTP, port 8080, notebooks on the volume `kbnook-data` |
| Secret `kbnook-token` in `kbnook` | `KBNOOK_TOKEN`: the server refuses a call without `Authorization: Bearer <token>` |
| Secret `kbnook-token` in `kagent` | the same token as a whole header value, for the `RemoteMCPServer` |
| `RemoteMCPServer` `kbnook` | tells kagent where the server is and which header to send |
| Agent `memory-example` | names five of the ten tools and says in its prompt when to read and when to write |

## Choices to make

- **One notebook or one per Agent.** `/mcp` is the server's default notebook (`KBNOOK_NOTEBOOK`, here `agents`), shared by every Agent that uses the `RemoteMCPServer`. That is why the prompt gives the Agent an id prefix. For a notebook of one Agent, add a `RemoteMCPServer` whose URL ends in `/mcp/<notebook>`; the server creates the notebook on first use.
- **The tool list.** An Agent that only remembers needs `note_search`, `note_read`, `note_list`, `note_write` and `note_edit`. Leave `note_delete` out unless losing a note is acceptable, and add `adr_create` and `adr_update` for an Agent that records decisions. Not every harness applies the list: check what your Agent can call by asking it.
- **The prompt.** The tools alone do nothing: an Agent reads and writes its notebook when its prompt says when. Keep the lines about secrets and about saying "from my notes" only for what a note tool returned.
- **Who can reach the server.** Notebooks separate data, not callers: whoever has the token can read and write every notebook. Use one server per trust boundary, and a NetworkPolicy on the namespace `kbnook` where the cluster enforces them.
- **Storage.** The volume allows one replica. For more, or to lose nothing with the node, set `KBNOOK_DATA` to `s3://bucket/prefix` (see "Configuration" in the main README) and remove the volume.

## Tested

On kagent v1.1.0 on a kind cluster (arm64), with kbnook `0.0.3`: 10 tools discovered, a call without the token answered 401, a fact written in one Session was read in the next, and the note was still there after a restart of the kbnook pod. Not tested: S3 storage with these files, a notebook per Agent, linux/amd64.
