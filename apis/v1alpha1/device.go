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

package v1alpha1

import (
	"encoding/json"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"

	"github.com/homeplaneio/homeplane-runtime/contract"
)

// A Device is the seam between the generated per-kind managed resources
// and the single generic nop controller: every kind exposes its desired
// and observed payload as flat contract data, so one external client
// serves all of them.
// +kubebuilder:object:generate=false
type Device interface {
	resource.ModernManaged

	// ContractKind is the homeplane device contract kind.
	ContractKind() contract.Kind
	// Desired returns the set forProvider fields as flat contract data
	// (empty for observe-only kinds and untouched specs).
	Desired() (contract.Data, error)
	// SetObserved replaces the atProvider fields from flat contract data.
	SetObserved(contract.Data) error
	// AppliedGeneration is the MR generation last applied to the device.
	AppliedGeneration() int64
	// SetAppliedGeneration records the generation applied to the device.
	SetAppliedGeneration(int64)
}

// desiredOf flattens a forProvider struct into contract data: set fields
// land under their contract names, omitempty fields stay absent.
func desiredOf(params any) (contract.Data, error) {
	d := contract.Data{}
	if err := d.SetStatus(params); err != nil {
		return nil, err
	}
	return d, nil
}

// remarshal copies from into into via JSON, so contract data lands in the
// typed observation under the shared field names.
func remarshal(from, into any) error {
	raw, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}
