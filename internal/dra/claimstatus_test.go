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
	"testing"
	"time"

	resourceapi "k8s.io/api/resource/v1"
	"k8s.io/utils/ptr"

	"github.com/homeplaneio/homeplane-runtime/contract"
	hpdra "github.com/homeplaneio/homeplane-runtime/dra"

	"github.com/homeplane-io/provider-nop/internal/nop"
)

func resolved(address string) hpdra.ResolvedDevice {
	return hpdra.ResolvedDevice{Attrs: map[resourceapi.QualifiedName]resourceapi.DeviceAttribute{
		resourceapi.QualifiedName(contract.AttrAddress): {StringValue: ptr.To(address)},
		resourceapi.QualifiedName(contract.AttrID):      {StringValue: ptr.To(address)},
	}}
}

func TestReadStatusMotionSeq(t *testing.T) {
	store := nop.NewStore()
	store.Seed([]nop.SeedSpec{{Kind: contract.KindMotionSensor, Address: "pir", State: nop.DefaultState(contract.KindMotionSensor)}})
	r := &reader{store: store, now: time.Now}
	ctx := context.Background()

	// Quiet sensor: no motion, no seq.
	payload, health, err := r.ReadStatus(ctx, resolved("pir"), contract.Data{})
	if err != nil || payload.Bool("motion") || !health.Reachable {
		t.Fatalf("quiet read wrong: %v %v %v", payload, health, err)
	}

	// Motion starts: one seq increment against the published claim.
	if _, err := store.Inject("pir", nop.Injection{Motion: ptr.To(true)}); err != nil {
		t.Fatal(err)
	}
	payload, _, _ = r.ReadStatus(ctx, resolved("pir"), payload)
	seq, ok := payload.Int64("lastMotionSeq")
	if !payload.Bool("motion") || !ok || seq != 1 {
		t.Fatalf("motion start wrong: %v", payload)
	}

	// Still active on the next read: same seq (no double fire).
	payload, _, _ = r.ReadStatus(ctx, resolved("pir"), payload)
	if got, _ := payload.Int64("lastMotionSeq"); got != 1 {
		t.Fatalf("active motion re-bumped seq: %v", payload)
	}

	// Cleared, then active again: exactly one more increment.
	_, _ = store.Inject("pir", nop.Injection{Motion: ptr.To(false)})
	payload, _, _ = r.ReadStatus(ctx, resolved("pir"), payload)
	if payload.Bool("motion") {
		t.Fatalf("motion not cleared: %v", payload)
	}
	_, _ = store.Inject("pir", nop.Injection{Motion: ptr.To(true)})
	payload, _, _ = r.ReadStatus(ctx, resolved("pir"), payload)
	if got, _ := payload.Int64("lastMotionSeq"); got != 2 {
		t.Fatalf("second motion event seq wrong: %v", payload)
	}
}

func TestReadStatusButtonEventConsumedOnce(t *testing.T) {
	store := nop.NewStore()
	store.Seed([]nop.SeedSpec{{Kind: contract.KindButton, Address: "btn", State: nop.DefaultState(contract.KindButton)}})
	r := &reader{store: store, now: time.Now}
	ctx := context.Background()

	prev := contract.Data{"lastEventSeq": float64(41)}
	if _, err := store.Inject("btn", nop.Injection{Event: &nop.Event{Type: "short", Channel: 2}, EventNonce: "n1"}); err != nil {
		t.Fatal(err)
	}
	payload, _, _ := r.ReadStatus(ctx, resolved("btn"), prev)
	if seq, _ := payload.Int64("lastEventSeq"); seq != 42 || payload.String("lastEventType") != "short" {
		t.Fatalf("button event wrong: %v", payload)
	}

	// Next read carries the event fields without a new seq.
	payload, _, _ = r.ReadStatus(ctx, resolved("btn"), payload)
	if seq, _ := payload.Int64("lastEventSeq"); seq != 42 {
		t.Fatalf("carried seq wrong: %v", payload)
	}
}

func TestReadStatusReachabilityAndMissingDevice(t *testing.T) {
	store := nop.NewStore()
	store.Seed([]nop.SeedSpec{{Kind: contract.KindSwitch, Address: "sw", State: nop.DefaultState(contract.KindSwitch)}})
	r := &reader{store: store, now: time.Now}
	ctx := context.Background()

	if _, err := store.Inject("sw", nop.Injection{Reachable: ptr.To(false)}); err != nil {
		t.Fatal(err)
	}
	_, health, err := r.ReadStatus(ctx, resolved("sw"), contract.Data{})
	if err != nil || health.Reachable || health.Reason != "Injected" {
		t.Fatalf("reachability injection wrong: %+v %v", health, err)
	}

	if _, _, err := r.ReadStatus(ctx, resolved("ghost"), contract.Data{}); err == nil {
		t.Fatal("missing device did not error")
	}
}
