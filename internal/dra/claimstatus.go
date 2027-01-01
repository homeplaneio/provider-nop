/*
Copyright 2026 The Homeplane Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package dra

import (
	"context"
	"time"

	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"

	"github.com/homeplaneio/homeplane-runtime/contract"
	hpdra "github.com/homeplaneio/homeplane-runtime/dra"

	"github.com/homeplane-io/provider-nop/apis/v1alpha1"
	"github.com/homeplane-io/provider-nop/internal/nop"
)

// resyncInterval is how often an allocated claim is re-polled. Reads are
// in-memory, so this is cheap; injections and MR writes additionally
// nudge the affected claims immediately.
const resyncInterval = 10 * time.Second

// SetupClaimStatus adds the generic claim-status controller with the nop
// store reader. Every generated MR kind is watched by external-name, so a
// write echoes into the claim at watch latency, not resync latency.
//
// RBAC: needs get/list/watch on resourceclaims and update/patch on
// resourceclaims/status (emitted by the homeplane Integration; see
// examples/install/rbac.yaml for out-of-cluster dev).
func SetupClaimStatus(mgr ctrl.Manager, o controller.Options, store *nop.Store) (*hpdra.Nudger, error) {
	watches := make([]hpdra.WatchSource, 0, len(v1alpha1.Devices))
	for _, e := range v1alpha1.Devices {
		watches = append(watches, hpdra.WatchAddressedObject(e.New()))
	}
	return hpdra.SetupClaimStatus(mgr, o, Driver, &reader{store: store, now: time.Now}, hpdra.ClaimStatusOptions{
		Resync:  resyncInterval,
		Watches: watches,
	})
}

// reader builds the flat contract payload for one allocated simulated
// device. One-shot injections (button events, doorbell presses) are
// consumed here, and their sequence numbers derive from the previously
// published claim data — the claim is the persistence, so rule dedup
// semantics match the real providers.
type reader struct {
	store *nop.Store
	now   func() time.Time
}

func (r *reader) ReadStatus(_ context.Context, dev hpdra.ResolvedDevice, prev contract.Data) (contract.Data, hpdra.Health, error) {
	address := dev.Address()
	read, ok := r.store.ConsumeClaimRead(address)
	if !ok {
		// Not (yet) seeded: skip this round, keep the previous status.
		return nil, hpdra.Health{}, errors.Errorf("device %s not in the simulated fleet (yet)", address)
	}

	payload := contract.Data{keyKind: string(read.Kind), keyAddress: address}
	for k, v := range read.State {
		payload[k] = v
	}

	switch read.Kind { //nolint:exhaustive // only the event-bearing kinds need seq bookkeeping
	case contract.KindMotionSensor:
		// One seq increment per false->true level transition against the
		// published claim: re-applied injections cannot double-fire.
		contract.AdvanceMotion(payload, prev, read.MotionActive, r.now())

	case contract.KindButton:
		payload.Carry(prev, "lastEventType", "lastEventSeq", "lastEventAt", "lastEventChannel")
		if read.Event != nil {
			seq, _ := prev.Int64("lastEventSeq")
			contract.AdvanceEvent(payload, seq+1, read.Event.Type, read.Event.Channel, r.now())
		}

	case contract.KindCamera:
		payload["pressed"] = read.Press
		payload.Carry(prev, "lastPressSeq", "lastPressAt")
		if read.Press {
			seq, _ := prev.Int64("lastPressSeq")
			payload["lastPressSeq"] = seq + 1
			payload["lastPressAt"] = r.now().UTC().Format(time.RFC3339)
		}
	}

	health := hpdra.Health{Reachable: read.Reachable}
	if !health.Reachable {
		health.Reason = "Injected"
		health.Message = "reachability disabled through the injection ConfigMap"
	}
	return payload, health, nil
}
