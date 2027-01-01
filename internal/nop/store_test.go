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

package nop

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"

	"github.com/homeplaneio/homeplane-runtime/contract"

	"github.com/homeplane-io/provider-nop/apis/v1alpha1"
)

func seeded(t *testing.T, specs ...SeedSpec) *Store {
	t.Helper()
	s := NewStore()
	s.Seed(specs)
	return s
}

func TestSeedPreservesLiveState(t *testing.T) {
	s := seeded(t, SeedSpec{Kind: contract.KindSwitch, Address: "a", State: contract.Data{fieldPower: false}})
	if err := s.Apply("a", contract.Data{fieldPower: true}); err != nil {
		t.Fatal(err)
	}

	// Reseeding the same address must not revert the live state; a new
	// address starts from its initial state.
	s.Seed([]SeedSpec{
		{Kind: contract.KindSwitch, Address: "a", State: contract.Data{fieldPower: false}},
		{Kind: contract.KindLight, Address: "b", State: contract.Data{fieldPower: false}},
	})
	r, ok := s.Get("a")
	if !ok || r.State[fieldPower] != true {
		t.Fatalf("live state lost on reseed: %v", r.State)
	}
	if _, ok := s.Get("b"); !ok {
		t.Fatal("new device not seeded")
	}
	if got := len(s.Snapshot()); got != 2 {
		t.Fatalf("snapshot has %d devices, want 2", got)
	}
}

func TestApplyEchoesDesiredIntoStatus(t *testing.T) {
	s := seeded(t, SeedSpec{Kind: contract.KindLight, Address: "l", State: DefaultState(contract.KindLight)})
	if err := s.Apply("l", contract.Data{fieldPower: true, "brightness": float64(42)}); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Get("l")
	if r.State[fieldPower] != true || r.State["brightness"] != float64(42) {
		t.Fatalf("echo missing: %v", r.State)
	}
}

func TestApplyTimerRevertsPower(t *testing.T) {
	now := time.Now()
	s := seeded(t, SeedSpec{Kind: contract.KindSwitch, Address: "sw", State: DefaultState(contract.KindSwitch)})
	s.now = func() time.Time { return now }

	if err := s.Apply("sw", contract.Data{fieldPower: true, "timerSeconds": float64(60)}); err != nil {
		t.Fatal(err)
	}
	s.Tick() // not due yet
	if r, _ := s.Get("sw"); r.State[fieldPower] != true {
		t.Fatal("timer fired early")
	}

	now = now.Add(61 * time.Second)
	s.Tick()
	if r, _ := s.Get("sw"); r.State[fieldPower] != false {
		t.Fatal("timer did not revert power")
	}

	// A plain on-write cancels a running timer: permanent on.
	now = now.Add(time.Second)
	if err := s.Apply("sw", contract.Data{fieldPower: true, "timerSeconds": float64(30)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply("sw", contract.Data{fieldPower: true}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	s.Tick()
	if r, _ := s.Get("sw"); r.State[fieldPower] != true {
		t.Fatal("plain on-write did not cancel the timer")
	}
}

func TestApplyApplianceAndCoverSemantics(t *testing.T) {
	s := seeded(t,
		SeedSpec{Kind: contract.KindWashingMachine, Address: "wm", State: DefaultState(contract.KindWashingMachine)},
		SeedSpec{Kind: contract.KindCover, Address: "cv", State: DefaultState(contract.KindCover)},
		SeedSpec{Kind: contract.KindWaterHeater, Address: "wh", State: DefaultState(contract.KindWaterHeater)},
	)

	if err := s.Apply("wm", contract.Data{fieldPower: true}); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Get("wm"); r.State[fieldPower] != "On" || r.State["operationState"] != "Run" {
		t.Fatalf("appliance power mapping wrong: %v", r.State)
	}

	if err := s.Apply("cv", contract.Data{"position": float64(100)}); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Get("cv"); r.State["state"] != "open" || r.State["position"] != float64(100) {
		t.Fatalf("cover semantics wrong: %v", r.State)
	}

	if err := s.Apply("wh", contract.Data{"charge": true, "mode": "High"}); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Get("wh"); r.State["charging"] != true || r.State["mode"] != "High" {
		t.Fatalf("waterheater semantics wrong: %v", r.State)
	}
}

func TestInjectDedupesEventNonces(t *testing.T) {
	s := seeded(t, SeedSpec{Kind: contract.KindButton, Address: "btn", State: DefaultState(contract.KindButton)})

	inj := Injection{Event: &Event{Type: "short", Channel: 1}, EventNonce: "n1"}
	if changed, err := s.Inject("btn", inj); err != nil || !changed {
		t.Fatalf("first inject: changed=%v err=%v", changed, err)
	}
	// The same nonce re-applied queues nothing.
	if changed, _ := s.Inject("btn", inj); changed {
		t.Fatal("same nonce re-queued an event")
	}

	r, _ := s.ConsumeClaimRead("btn")
	if r.Event == nil || r.Event.Type != "short" || r.Event.Channel != 1 {
		t.Fatalf("event not consumed: %+v", r.Event)
	}
	// Consumed means gone.
	if r, _ = s.ConsumeClaimRead("btn"); r.Event != nil {
		t.Fatal("event consumed twice")
	}

	// A new nonce queues again.
	if changed, _ := s.Inject("btn", Injection{Event: &Event{Type: "long", Channel: 2}, EventNonce: "n2"}); !changed {
		t.Fatal("new nonce ignored")
	}
}

func TestInjectStateMotionReachable(t *testing.T) {
	s := seeded(t, SeedSpec{Kind: contract.KindMotionSensor, Address: "pir", State: DefaultState(contract.KindMotionSensor)})

	if _, err := s.Inject("pir", Injection{State: contract.Data{"battery": float64(7)}, Motion: ptr.To(true), Reachable: ptr.To(false)}); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Get("pir")
	if !r.MotionActive || r.Reachable || r.State["battery"] != float64(7) {
		t.Fatalf("injection missing: %+v", r)
	}
}

func TestFleetFromConfig(t *testing.T) {
	spec := v1alpha1.ProviderConfigSpec{
		Devices: []v1alpha1.SeedDevice{
			{Kind: "switch", Address: "hoflicht", Name: ptr.To("Hoflicht"), Room: ptr.To("yard"), State: &runtime.RawExtension{Raw: []byte(`{"power":true}`)}},
		},
		AllKindsFleet: ptr.To(true),
	}
	fleet, err := FleetFromConfig(spec)
	if err != nil {
		t.Fatal(err)
	}
	// 1 configured + one default per contract kind.
	if want := 1 + len(contract.Kinds()); len(fleet) != want {
		t.Fatalf("fleet has %d devices, want %d", len(fleet), want)
	}
	if fleet[0].Address != "hoflicht" || fleet[0].State[fieldPower] != true || fleet[0].Room != "yard" {
		t.Fatalf("configured device wrong: %+v", fleet[0])
	}

	// Defaults exist for every kind so the contract payloads are complete.
	for _, k := range contract.Kinds() {
		if len(DefaultState(k)) == 0 {
			t.Fatalf("kind %s has no default state", k)
		}
	}

	if _, err := FleetFromConfig(v1alpha1.ProviderConfigSpec{Devices: []v1alpha1.SeedDevice{{Kind: "flux", Address: "x"}}}); err == nil {
		t.Fatal("unknown kind accepted")
	}
}
