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
	"time"

	"github.com/homeplaneio/homeplane-runtime/contract"
)

// fieldPower is the contract's power field, spelled once: a boolean on
// relays and lights, watts on meters, and the BSH state string on the
// appliance kinds.
const fieldPower = "power"

// applianceKinds are the Home Connect appliance kinds, whose desired
// power is a boolean but whose status power is the BSH state string.
var applianceKinds = map[contract.Kind]bool{
	contract.KindWashingMachine: true,
	contract.KindDryer:          true,
	contract.KindDishwasher:     true,
	contract.KindCoffeeMaker:    true,
	contract.KindWarmingDrawer:  true,
}

// applyLocked echoes one desired payload into the device state. The
// generic rule — every desired field that is also one of the kind's
// status fields lands verbatim — covers lights, thermostats, battery
// mode, evcharger current and the like; the per-kind carve-outs are the
// write semantics a real device would have.
func applyLocked(d *device, desired contract.Data, now time.Time) {
	echoStatusFields(d, desired)

	switch {
	case d.Kind == contract.KindSwitch || d.Kind == contract.KindLight:
		applyTimer(d, desired, now)
	case applianceKinds[d.Kind]:
		applyAppliancePower(d, desired)
	case d.Kind == contract.KindCover:
		applyCoverState(d, desired)
	case d.Kind == contract.KindPanel:
		applyPanelNotification(d, desired)
	case d.Kind == contract.KindWaterHeater:
		if charge, ok := desired["charge"].(bool); ok {
			d.State["charging"] = charge
		}
	}
}

// echoStatusFields lands every desired field that is also a status field
// of the kind verbatim (the appliance power string is mapped separately).
func echoStatusFields(d *device, desired contract.Data) {
	status := map[string]bool{}
	for _, f := range contract.StatusFields[d.Kind] {
		status[f] = true
	}
	for k, v := range desired {
		if !status[k] || (k == fieldPower && applianceKinds[d.Kind]) {
			continue
		}
		d.State[k] = v
	}
}

// applyTimer is the stairwell semantics, like a relay's toggle_after: a
// power-on write with timerSeconds arms a revert-to-off countdown; any
// other power write cancels a running one (a plain on upgrades a timed on
// to a permanent on).
func applyTimer(d *device, desired contract.Data, now time.Time) {
	power, ok := desired[fieldPower].(bool)
	if !ok {
		return
	}
	d.timerDeadline = time.Time{}
	if timer, set := desired.Int64("timerSeconds"); set && timer > 0 && power {
		d.timerDeadline = now.Add(time.Duration(timer) * time.Second)
	}
}

// applyAppliancePower maps the boolean desired power to the BSH state
// strings a Home Connect appliance would report.
func applyAppliancePower(d *device, desired contract.Data) {
	power, ok := desired[fieldPower].(bool)
	if !ok {
		return
	}
	if power {
		d.State[fieldPower] = "On"
		d.State["operationState"] = "Run"
	} else {
		d.State[fieldPower] = "Standby"
		d.State["operationState"] = "Ready"
	}
}

// applyCoverState moves the simulated cover instantly: the state string
// tracks the written position.
func applyCoverState(d *device, desired contract.Data) {
	pos, ok := desired.Int64("position")
	if !ok {
		return
	}
	switch {
	case pos <= 0:
		d.State["state"] = "closed"
	case pos >= 100:
		d.State["state"] = "open"
	default:
		d.State["state"] = "stopped"
	}
}

// applyPanelNotification makes exactly-once notification delivery
// observable through lastNotifiedSeq, like a real panel acknowledging the
// seq.
func applyPanelNotification(d *device, desired contract.Data) {
	n, ok := desired["notification"].(map[string]any)
	if !ok {
		return
	}
	if seq, ok := n["seq"].(string); ok {
		d.State["lastNotifiedSeq"] = seq
	}
}
