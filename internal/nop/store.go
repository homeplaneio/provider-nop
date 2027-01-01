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

// Package nop is the simulated device fleet behind provider-nop. Every
// device lives in memory: the seeder fills the fleet from the
// ClusterProviderConfig, managed-resource writes are echoed into device
// state (with real stairwell-timer semantics on switches and lights), and
// tests drive events — motion, button presses, sensor values,
// reachability — through the ConfigMap injection controller.
package nop

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/homeplaneio/homeplane-runtime/contract"
)

// An Event is one queued button/doorbell edge, consumed exactly once by
// the next claim-status read.
type Event struct {
	// Type is the button event type (short/long/double/triple).
	Type string
	// Channel is the pressed key, 1-based.
	Channel int
}

// A device is one simulated fleet member. State holds the kind's flat
// contract status fields; one-shot events and the revert timer live next
// to it as runtime bookkeeping.
type device struct {
	Kind    contract.Kind
	Address string
	Name    string
	Room    string

	State        contract.Data
	Reachable    bool
	MotionActive bool

	pendingEvent *Event
	pendingPress bool
	// lastEventNonce/lastPressNonce dedupe ConfigMap injections: the same
	// nonce re-applied (or re-listed on restart) queues no second event.
	lastEventNonce string
	lastPressNonce string

	// timerDeadline is the running revert-to-off deadline (zero = none).
	timerDeadline time.Time
}

// A SeedSpec is one device to seed into the fleet.
type SeedSpec struct {
	Kind    contract.Kind
	Address string
	Name    string
	Room    string
	// State is the initial flat contract status payload.
	State contract.Data
}

// A DeviceView is one device's inventory-facing identity.
type DeviceView struct {
	Kind    contract.Kind
	Address string
	Name    string
	Room    string
}

// A ClaimRead is everything the claim-status reader needs for one device.
// Event and Press are consumed: a queued one-shot appears in exactly one
// read (a read whose status publish fails drops it — acceptable for a
// test provider).
type ClaimRead struct {
	Kind         contract.Kind
	State        contract.Data
	Reachable    bool
	MotionActive bool
	Event        *Event
	Press        bool
}

// An Injection is one parsed ConfigMap state/event injection.
type Injection struct {
	// State is merged into the device's flat contract status fields.
	State contract.Data
	// Motion sets the motion sensor's live motion level. Sequence numbers
	// stay with the claim-status reader: only a false->true transition
	// against the published claim bumps lastMotionSeq.
	Motion *bool
	// Reachable flips the device's Reachable condition.
	Reachable *bool
	// Event queues one button event; EventNonce dedupes re-applies.
	Event      *Event
	EventNonce string
	// Press queues one doorbell press (camera kinds); the string dedupes.
	Press *string
}

// A Store is the in-memory simulated fleet, keyed by device address.
type Store struct {
	mu      sync.Mutex
	devices map[string]*device

	// now is the clock, injectable for tests.
	now func() time.Time

	onChange func()
	onDevice func(address string)
}

// NewStore returns an empty fleet.
func NewStore() *Store {
	return &Store{devices: map[string]*device{}, now: time.Now}
}

// OnChange registers the inventory-changed hook (publisher trigger).
func (s *Store) OnChange(fn func()) { s.onChange = fn }

// OnDevice registers the device-state-changed hook (claim nudge).
func (s *Store) OnDevice(fn func(address string)) { s.onDevice = fn }

// Seed replaces the fleet with the given specs. A surviving address keeps
// its live state and runtime bookkeeping (timers, queued events) unless
// its kind changed; new addresses start from the spec's initial state.
// The inventory hook fires when the device set or its identity changed.
func (s *Store) Seed(specs []SeedSpec) {
	s.mu.Lock()
	changed := false
	next := make(map[string]*device, len(specs))
	for _, spec := range specs {
		if _, dup := next[spec.Address]; dup {
			continue
		}
		if old, ok := s.devices[spec.Address]; ok && old.Kind == spec.Kind {
			if old.Name != spec.Name || old.Room != spec.Room {
				old.Name, old.Room = spec.Name, spec.Room
				changed = true
			}
			next[spec.Address] = old
			continue
		}
		state := contract.Data{}
		for k, v := range spec.State {
			state[k] = v
		}
		next[spec.Address] = &device{
			Kind: spec.Kind, Address: spec.Address, Name: spec.Name, Room: spec.Room,
			State: state, Reachable: true,
		}
		changed = true
	}
	if len(next) != len(s.devices) {
		changed = true
	}
	s.devices = next
	s.mu.Unlock()

	if changed && s.onChange != nil {
		s.onChange()
	}
}

// Snapshot lists the fleet for the DRA inventory, in stable address order.
func (s *Store) Snapshot() []DeviceView {
	s.mu.Lock()
	out := make([]DeviceView, 0, len(s.devices))
	for _, d := range s.devices {
		out = append(out, DeviceView{Kind: d.Kind, Address: d.Address, Name: d.Name, Room: d.Room})
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })
	return out
}

// Get returns one device's current state (a copy) for the MR controller.
func (s *Store) Get(address string) (ClaimRead, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[address]
	if !ok {
		return ClaimRead{}, false
	}
	return ClaimRead{Kind: d.Kind, State: copyData(d.State), Reachable: d.Reachable, MotionActive: d.MotionActive}, true
}

// ConsumeClaimRead returns one device's state for the claim-status reader,
// consuming any queued one-shot event or press.
func (s *Store) ConsumeClaimRead(address string) (ClaimRead, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[address]
	if !ok {
		return ClaimRead{}, false
	}
	r := ClaimRead{Kind: d.Kind, State: copyData(d.State), Reachable: d.Reachable, MotionActive: d.MotionActive, Event: d.pendingEvent, Press: d.pendingPress}
	d.pendingEvent = nil
	d.pendingPress = false
	return r, true
}

// Apply echoes a managed resource's desired fields into the device state:
// every desired field that is also a status field of the kind lands
// verbatim, plus the per-kind write semantics (timer arming, appliance
// power mapping, panel notification delivery). Missing devices error —
// the claim may outpace the seeder; the reconciler retries.
func (s *Store) Apply(address string, desired contract.Data) error {
	s.mu.Lock()
	d, ok := s.devices[address]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("no simulated device %q in the fleet", address)
	}
	applyLocked(d, desired, s.now())
	s.mu.Unlock()

	if s.onDevice != nil {
		s.onDevice(address)
	}
	return nil
}

// Inject applies a ConfigMap injection and reports whether anything
// changed (the caller nudges claims only then).
func (s *Store) Inject(address string, inj Injection) (bool, error) {
	s.mu.Lock()
	d, ok := s.devices[address]
	if !ok {
		s.mu.Unlock()
		return false, fmt.Errorf("no simulated device %q in the fleet", address)
	}
	changed := false
	for k, v := range inj.State {
		d.State[k] = v
		changed = true
	}
	if inj.Motion != nil && d.MotionActive != *inj.Motion {
		d.MotionActive = *inj.Motion
		changed = true
	}
	if inj.Reachable != nil && d.Reachable != *inj.Reachable {
		d.Reachable = *inj.Reachable
		changed = true
	}
	if inj.Event != nil && inj.EventNonce != d.lastEventNonce {
		ev := *inj.Event
		d.pendingEvent = &ev
		d.lastEventNonce = inj.EventNonce
		changed = true
	}
	if inj.Press != nil && *inj.Press != d.lastPressNonce {
		d.pendingPress = true
		d.lastPressNonce = *inj.Press
		changed = true
	}
	s.mu.Unlock()

	if changed && s.onDevice != nil {
		s.onDevice(address)
	}
	return changed, nil
}

// Tick expires due revert timers: an expired switch/light turns off, like
// a relay firmware's toggle_after.
func (s *Store) Tick() {
	now := s.now()
	s.mu.Lock()
	var expired []string
	for _, d := range s.devices {
		if d.timerDeadline.IsZero() || now.Before(d.timerDeadline) {
			continue
		}
		d.timerDeadline = time.Time{}
		d.State["power"] = false
		expired = append(expired, d.Address)
	}
	s.mu.Unlock()

	if s.onDevice != nil {
		for _, a := range expired {
			s.onDevice(a)
		}
	}
}

func copyData(d contract.Data) contract.Data {
	out := make(contract.Data, len(d))
	for k, v := range d {
		out[k] = v
	}
	return out
}
