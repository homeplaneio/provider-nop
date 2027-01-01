# provider-nop

A Crossplane provider simulating **every homeplane device kind with no
hardware**, in the spirit of
[crossplane-contrib/provider-nop](https://github.com/crossplane-contrib/provider-nop).
It exists so the homeplane platform — the Integration install path, the
DRA device flow, and above all the rules engine — can be tested
end-to-end on a throwaway kind cluster.

## What it does

- **One managed-resource kind per contract kind** (Light, Switch, Cover,
  Thermostat, …, 25 in total), generated from
  `homeplane-runtime/contract` by `hack/genkinds`. Regenerating is the
  drift guard against the device contract.
- **The fleet is the ClusterProviderConfig**: the homeplane Integration's
  `connection` block declares the simulated devices (kind, address, room,
  initial state); `allKindsFleet: true` adds one default device per kind.
  See [examples/install/integration.yaml](examples/install/integration.yaml).
- **DRA driver** `nop.homeplane.io`: the fleet is published as
  ResourceSlices (pool `sim`) and live state lands in allocated
  ResourceClaims, exactly like the real providers.
- **Echo write semantics**: a managed resource's `forProvider` fields are
  applied to the in-memory device and echoed into `atProvider` /
  the claim, last-writer-wins per generation. A switch/light
  `timerSeconds` arms a real revert-to-off countdown (stairwell
  semantics, like a relay's `toggle_after`).
- **Declarative event injection**: a ConfigMap labeled
  `nop.homeplane.io/device: <address>` drives the device —

  | key | value | effect |
  |---|---|---|
  | `state` | JSON object | merged into the flat contract status fields |
  | `motion` | `"true"`/`"false"` | motion level; seq bumps only on false→true |
  | `event` | `"<type>:<channel>:<nonce>"` | one button event per nonce change |
  | `press` | `"<nonce>"` | one doorbell press per nonce change |
  | `reachable` | `"true"`/`"false"` | flips the Reachable claim condition |

  Sequence numbers (`lastMotionSeq`, `lastEventSeq`, `lastPressSeq`) are
  derived from the previously published claim data — the claim is the
  persistence — so rule dedup behaves exactly as with real providers.

## Install

On the homeplane platform, apply the Integration (the name **must** be
`nop` — the API group and kind routing derive from it):

```sh
kubectl apply -f examples/install/integration.yaml
```

Standalone (development): `examples/install/provider.yaml` +
`examples/install/rbac.yaml` + `examples/provider/config.yaml`, or run
out-of-cluster with `make install-crds run`.

## Development

```sh
make reviewable   # generate + lint + test
make image        # build the runtime image
make xpkg.build   # build the Crossplane package
```

The end-to-end suite that exercises this provider lives in the main
homeplane repository under `e2e/`.
