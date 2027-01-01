# provider-nop

A native [Crossplane](https://crossplane.io) v2 provider **and DRA driver**
for **simulated devices** — every Homeplane device kind, entirely in
memory, no hardware and no network. Part of
[Homeplane](https://homeplane.io) — Kubernetes-native home automation,
where it is the end-to-end test vehicle for the install path, the DRA
device flow, and the rules engine.

- The **ClusterProviderConfig is the fleet**: it declares the simulated
  devices (kind, address, room, initial state), and `allKindsFleet: true`
  adds one default device per kind, addressed `nop-<kind>-1`.
- The fleet is published as **ResourceSlices** (`resource.k8s.io/v1`,
  driver `nop.homeplane.io`, pool `sim`), and live state is written into
  `ResourceClaim.status.devices[].data` — exactly like the real providers.
- One **namespaced managed-resource kind per contract kind** (`Light`,
  `Switch`, `Cover`, `Thermostat`, …, 25 in total), generated from
  `homeplane-runtime/contract` by `hack/genkinds`.
- Events are injected declaratively: a **ConfigMap** labeled
  `nop.homeplane.io/device: <address>` drives motion, button events,
  sensor values, and reachability.
- No credentials, no ports, no hostNetwork.

## How it works

Each seeded device lives in an in-memory store. Writes echo: a managed
resource's `forProvider` fields are applied to the device and land
verbatim in `status.atProvider` and the allocated claim's data. A power-on
write with `timerSeconds` on a switch or light arms a revert-to-off
countdown (stairwell semantics); any other power write cancels it.

Events come from ConfigMaps. A ConfigMap labeled
`nop.homeplane.io/device: <address>` drives the device through its data
keys (all values are strings):

| Key | Value | Effect |
|---|---|---|
| `state` | JSON object | merged into the flat contract status fields |
| `motion` | `"true"`/`"false"` | the motion level; bumps `lastMotionSeq` only on false → true |
| `event` | `"<type>:<channel>:<nonce>"` | one button event per nonce change |
| `press` | `"<nonce>"` | one doorbell press per nonce change |
| `reachable` | `"true"`/`"false"` | flips the `Reachable` claim condition |

Sequence numbers (`lastMotionSeq`, `lastEventSeq`, `lastPressSeq`) are
derived from the previously published claim data, so a re-applied
injection cannot double-fire rules — dedup behaves exactly as with the
real providers.

## Supported devices

One managed-resource kind per Homeplane contract kind, 25 in total.
Settable kinds (with a `forProvider` spec): `Light`, `Switch`, `Cover`,
`Thermostat`, `WallThermostat`, `Battery`, `Panel`, `WaterHeater`,
`EvCharger`, `WashingMachine`, `Dryer`, `Dishwasher`, `CoffeeMaker`,
`WarmingDrawer`. The rest (`Contact`, `Button`, `SmartMeter`, `Solar`,
`MotionSensor`, `Camera`, `GasMeter`, `Sensor`, `Weather`, `Archive`,
`Collection`) are observe-only.

## Semantics: last writer wins

The spec is applied **once per `metadata.generation`** (tracked in
`status.atProvider.appliedGeneration`). An injected state change updates
`status.atProvider` and is never reverted. The device address is the
**external identifier**, carried in the `crossplane.io/external-name`
annotation (not the spec).

## Installation

### Via the Homeplane Platform (recommended)

Apply an `Integration`. The name must be `nop`: the provider API group
`nop.homeplane.io` and the claim-kind to MR-kind routing derive from it.
The `connection` block lands verbatim in the ClusterProviderConfig and
declares the fleet:

```yaml
apiVersion: install.homeplane.io/v1alpha1
kind: Integration
metadata:
  name: nop
spec:
  package: ghcr.io/homeplaneio/provider-nop:v0.1.0
  connection:
    allKindsFleet: true
    devices:
      - kind: switch
        address: hoflicht
        name: Hoflicht
        room: yard
        state: { power: false }
      - kind: motionsensor
        address: einfahrt
        room: yard
        state: { motion: false }
```

[examples/install/integration.yaml](examples/install/integration.yaml)
carries a larger fleet.

### Standalone / local development

```sh
make install-crds        # kubectl apply -f package/crds
make run                 # runs against the current kubecontext
kubectl apply -f examples/provider/config.yaml   # ClusterProviderConfig "nop"
kubectl get resourceslices                        # the fleet appears
kubectl apply -f examples/devices/
kubectl get switches -A -w
```

To run in-cluster without the platform, apply
[examples/install/provider.yaml](examples/install/provider.yaml) and
[examples/install/rbac.yaml](examples/install/rbac.yaml) instead.

## Configuration

```yaml
apiVersion: nop.homeplane.io/v1alpha1
kind: ClusterProviderConfig
metadata:
  name: nop
spec:
  # One default device per contract kind (nop-<kind>-1) on top of the
  # explicit fleet below. Defaults to true when devices is empty.
  allKindsFleet: true
  devices:
    - kind: switch
      address: hoflicht
      name: Hoflicht
      room: yard
      state: { power: false }
    - kind: motionsensor
      address: einfahrt
      room: yard
      state: { motion: false }
```

## Notes

- The end-to-end suite that exercises this provider lives in the main
  homeplane repository under `e2e/`.
- `make generate` re-runs `hack/genkinds` against
  `homeplane-runtime/contract`, so the generated kinds track the device
  contract.

## License

Apache-2.0
