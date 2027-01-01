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
	"encoding/json"
	"fmt"

	"github.com/homeplaneio/homeplane-runtime/contract"

	"github.com/homeplane-io/provider-nop/apis/v1alpha1"
)

// DefaultRoom is where default-fleet devices live.
const DefaultRoom = "lab"

// defaultStates are each kind's initial status payloads: plausible
// resting values so freshly allocated claims publish a complete contract
// payload without any injection. DefaultState hands out copies.
var defaultStates = map[contract.Kind]contract.Data{
	contract.KindLight:          {fieldPower: false, "brightness": 0},
	contract.KindSwitch:         {fieldPower: false},
	contract.KindCover:          {"position": 0, "state": "closed"},
	contract.KindThermostat:     {"currentTemperature": 21.0, "setpoint": 21.0, "mode": "Auto", "valveLevel": 0},
	contract.KindWallThermostat: {"currentTemperature": 21.0, "setpoint": 21.0, "mode": "Auto"},
	contract.KindContact:        {"open": false},
	contract.KindButton:         {"supportedEvents": []any{"short", "long"}},
	contract.KindBattery:        {"mode": "Auto", "soc": 50, "state": "idle", "batteryPower": 0.0, "gridPower": 0.0, "solarPower": 0.0},
	contract.KindSmartMeter:     {fieldPower: 0.0},
	contract.KindSolar:          {fieldPower: 0.0, "energyDaily": 0.0, "energyTotal": 0.0, "producing": false},
	contract.KindMotionSensor:   {"motion": false, "battery": 100},
	contract.KindCamera:         {"pressed": false, "streamSource": "nop/camera", "battery": 100},
	contract.KindPanel:          {"name": "Nop Panel"},
	contract.KindWaterHeater:    {"currentTemperature": 45.0, "setpoint": 50.0, "mode": "Program", "charging": false},
	contract.KindGasMeter:       {fieldPower: 0.0, "energyTodayKWh": 0.0, "flameOn": false},
	contract.KindEvCharger:      {"state": "available", "vehicleConnected": false, "chargePower": 0.0, "maxCurrentA": 16},
	contract.KindSensor:         {"temperature": 21.0, "humidity": 50.0},
	contract.KindWeather:        {"condition": "sunny", "temperature": 18.0, "humidity": 55.0, "windSpeed": 8.0},
	contract.KindWashingMachine: applianceDefaults,
	contract.KindDryer:          applianceDefaults,
	contract.KindDishwasher:     applianceDefaults,
	contract.KindCoffeeMaker:    applianceDefaults,
	contract.KindWarmingDrawer:  applianceDefaults,
	contract.KindArchive:        {"healthy": true, "documentsCount": 0},
	contract.KindCollection:     {"tagName": "inbox", "documentsCount": 0},
}

var applianceDefaults = contract.Data{"connected": true, "operationState": "Ready", fieldPower: "Standby", "doorState": "Closed"}

// DefaultState is a kind's initial status payload (a fresh copy).
func DefaultState(kind contract.Kind) contract.Data {
	return copyData(defaultStates[kind])
}

// FleetFromConfig builds the seed list from one provider config spec: the
// configured devices plus, when allKindsFleet (default true on an empty
// device list), one default device per contract kind.
func FleetFromConfig(spec v1alpha1.ProviderConfigSpec) ([]SeedSpec, error) {
	var out []SeedSpec
	seen := map[string]bool{}

	for _, sd := range spec.Devices {
		kind := contract.Kind(sd.Kind)
		if !contract.Known(kind) {
			return nil, fmt.Errorf("device %q: unknown kind %q", sd.Address, sd.Kind)
		}
		if seen[sd.Address] {
			return nil, fmt.Errorf("duplicate device address %q", sd.Address)
		}
		seen[sd.Address] = true

		state := DefaultState(kind)
		if sd.State != nil && len(sd.State.Raw) > 0 {
			overlay := map[string]any{}
			if err := json.Unmarshal(sd.State.Raw, &overlay); err != nil {
				return nil, fmt.Errorf("device %q: cannot parse state: %w", sd.Address, err)
			}
			for k, v := range overlay {
				state[k] = v
			}
		}

		name := sd.Address
		if sd.Name != nil && *sd.Name != "" {
			name = *sd.Name
		}
		room := DefaultRoom
		if sd.Room != nil && *sd.Room != "" {
			room = *sd.Room
		}
		out = append(out, SeedSpec{Kind: kind, Address: sd.Address, Name: name, Room: room, State: state})
	}

	allKinds := len(spec.Devices) == 0
	if spec.AllKindsFleet != nil {
		allKinds = *spec.AllKindsFleet
	}
	if allKinds {
		for _, kind := range contract.Kinds() {
			address := fmt.Sprintf("nop-%s-1", kind)
			if seen[address] {
				continue
			}
			seen[address] = true
			out = append(out, SeedSpec{Kind: kind, Address: address, Name: address, Room: DefaultRoom, State: DefaultState(kind)})
		}
	}
	return out, nil
}
