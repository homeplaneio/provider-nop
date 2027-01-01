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
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// A ProviderConfigStatus defines the status of a Provider.
type ProviderConfigStatus struct {
	xpv2.ProviderConfigStatus `json:",inline"`
}

// A SeedDevice is one simulated device in the fleet.
type SeedDevice struct {
	// Kind is the homeplane device contract kind.
	// +kubebuilder:validation:Enum=light;switch;cover;thermostat;wallthermostat;contact;button;battery;smartmeter;solar;motionsensor;camera;panel;waterheater;gasmeter;evcharger;sensor;weather;washingmachine;dryer;dishwasher;coffeemaker;warmingdrawer;archive;collection
	Kind string `json:"kind"`

	// Address is the device's stable identifier: it becomes the
	// homeplane.io/address slice attribute and the managed resource's
	// crossplane.io/external-name.
	// +kubebuilder:validation:MinLength=1
	Address string `json:"address"`

	// Name is the device's human-readable name (homeplane.io/name).
	// Defaults to the address.
	// +optional
	Name *string `json:"name,omitempty"`

	// Room is the device's room (homeplane.io/room). Defaults to "lab".
	// +optional
	Room *string `json:"room,omitempty"`

	// State is the device's initial flat contract status payload, e.g.
	// {power: false} for a switch or {currentTemperature: 21.5} for a
	// thermostat. Keys must be the kind's contract status field names.
	// +kubebuilder:pruning:PreserveUnknownFields
	// +optional
	State *runtime.RawExtension `json:"state,omitempty"`
}

// A ProviderConfigSpec defines the simulated device fleet. The nop
// provider talks to no hardware: every device lives in memory, writes are
// echoed into status, and tests drive events through labeled ConfigMaps.
type ProviderConfigSpec struct {
	// Devices seeds the simulated fleet. Addresses must be unique.
	// +optional
	Devices []SeedDevice `json:"devices,omitempty"`

	// AllKindsFleet additionally seeds one default device per contract
	// kind, addressed nop-<kind>-1. Defaults to true when Devices is
	// empty, so an empty config still exercises every kind. Simulated
	// countdowns (the switch/light timerSeconds revert) always tick at
	// one-second resolution.
	// +optional
	AllKindsFleet *bool `json:"allKindsFleet,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion

// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="DEVICES",type="integer",JSONPath=".spec.devices[*]",priority=1
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,provider,nop}
// A ProviderConfig configures the nop simulated-device provider.
type ProviderConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ProviderConfigSpec   `json:"spec"`
	Status ProviderConfigStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ProviderConfigList contains a list of ProviderConfig
type ProviderConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ProviderConfig `json:"items"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion

// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="CONFIG-NAME",type="string",JSONPath=".providerConfigRef.name"
// +kubebuilder:printcolumn:name="RESOURCE-KIND",type="string",JSONPath=".resourceRef.kind"
// +kubebuilder:printcolumn:name="RESOURCE-NAME",type="string",JSONPath=".resourceRef.name"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,provider,nop}
// A ProviderConfigUsage indicates that a resource is using a ProviderConfig
// or a ClusterProviderConfig.
type ProviderConfigUsage struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	xpv2.TypedProviderConfigUsage `json:",inline"`
}

// +kubebuilder:object:root=true

// ProviderConfigUsageList contains a list of ProviderConfigUsage
type ProviderConfigUsageList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ProviderConfigUsage `json:"items"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion

// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Cluster,categories={crossplane,provider,nop}
// A ClusterProviderConfig configures the nop simulated-device provider,
// available to managed resources in all namespaces.
type ClusterProviderConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ProviderConfigSpec   `json:"spec"`
	Status ProviderConfigStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ClusterProviderConfigList contains a list of ClusterProviderConfig.
type ClusterProviderConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ClusterProviderConfig `json:"items"`
}
