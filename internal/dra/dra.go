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

// Package dra publishes the simulated fleet as DRA devices and writes its
// live state into allocated ResourceClaims. The generic driver side
// (slice publishing, the claim reconciler) comes from homeplane-runtime;
// this package supplies only the nop specifics: the store inventory and
// the per-kind claim payloads.
package dra

import (
	"context"

	resourceapi "k8s.io/api/resource/v1"

	"github.com/homeplaneio/homeplane-runtime/contract"
	hpdra "github.com/homeplaneio/homeplane-runtime/dra"

	"github.com/homeplane-io/provider-nop/internal/nop"
)

// Driver is this provider's DRA identity: driver name "nop.homeplane.io",
// pool label "nop.homeplane.io/pool".
var Driver = hpdra.Driver{Vendor: "nop"}

// Pool is the single DRA pool: one simulated fleet.
const Pool = "sim"

// Model is the published homeplane.io/model attribute.
const Model = "Nop Simulated"

// Inventory derives the DRA devices from the store's current fleet.
func Inventory(store *nop.Store) hpdra.Inventory {
	return hpdra.SinglePool(Pool, func(context.Context) ([]resourceapi.Device, error) {
		views := store.Snapshot()
		devices := make([]resourceapi.Device, 0, len(views))
		for _, v := range views {
			devices = append(devices, hpdra.NewDevice(Driver.DeviceName(v.Address)).
				Kind(v.Kind).
				ID(v.Address).
				Address(v.Address).
				Model(Model).
				Room(v.Room).
				Name(v.Name).
				Build())
		}
		return devices, nil
	})
}

// Flat contract payload keys written to the claim status.
const (
	keyKind    = contract.KeyKind
	keyAddress = contract.KeyAddress
)
