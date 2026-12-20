# kbnook as the memory of kagent Agents

Three files: `kbnook.yaml` runs the server in a cluster with the notebooks on a volume, `kbnook-s3.yaml` does the same with the notebooks in S3, and `agent.yaml` gives a [kagent](https://kagent.dev) Agent a notebook that outlives its Sessions.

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

## Notebooks in S3

Use `kbnook-s3.yaml` in place of `kbnook.yaml` when the notes must not depend on one volume. It needs one more Secret, and a bucket that exists:

```sh
kubectl -n kbnook create secret generic kbnook-s3 \
  --from-literal=access-key="<access key>" --from-literal=secret-key="<secret key>"
kubectl apply -f kbnook-s3.yaml
```

Set three values in the file:

| Variable | Value |
|---|---|
| `KBNOOK_DATA` | `s3://<bucket>/<prefix>`; each notebook is a folder under the prefix |
| `AWS_ENDPOINT_URL_S3` | the URL of an S3-compatible service (MinIO, RustFS); remove it for AWS S3 |
| `AWS_REGION` | the bucket's region; `us-east-1` for most S3-compatible services |

- **The bucket must exist.** kbnook does not create it and exits when it cannot reach it; the Deployment restarts the pod until it can.
- **The service must support conditional writes** (`If-Match` and `If-None-Match` on PUT). kbnook uses them to refuse a write over a newer version of a note. AWS S3, MinIO and RustFS support them.
- **On AWS with a role** for the pod (IRSA or Pod Identity), remove the two key variables and the Secret, and give the Deployment a ServiceAccount with the role.
- **Keep one replica.** The notes would be safe with more, but an MCP session lives in the pod that opened it. With two pods behind the Service, an Agent lost its memory tools in some Sessions.

The Agent and the `RemoteMCPServer` in `agent.yaml` are the same for both.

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
- **Storage.** A volume is the least to set up and ties the notes to one node. S3 (`kbnook-s3.yaml`) removes that tie. Both run one replica.

## Tested

On kagent v1.1.0 on a kind cluster (arm64), with kbnook `0.0.3`:

- `kbnook.yaml`: 10 tools discovered, a call without the token answered 401, a fact written in one Session was read in the next, and the note was still there after a restart of the kbnook pod.
- `kbnook-s3.yaml`, against MinIO in the cluster: a fact written in one Session was read in three new ones, and the note was still there after every kbnook pod was replaced. With two replicas the memory tools were missing in some Sessions, which is why the file has one.

Not tested: AWS S3 and a pod role, a notebook per Agent, linux/amd64.
