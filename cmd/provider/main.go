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

package main

import (
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/homeplaneio/homeplane-runtime/bootstrap"
	hpdra "github.com/homeplaneio/homeplane-runtime/dra"

	"github.com/homeplane-io/provider-nop/apis"
	nopctrl "github.com/homeplane-io/provider-nop/internal/controller"
	"github.com/homeplane-io/provider-nop/internal/dra"
	"github.com/homeplane-io/provider-nop/internal/nop"
	"github.com/homeplane-io/provider-nop/internal/version"
)

func main() {
	bootstrap.Run(bootstrap.Options{
		Name:        "provider-nop",
		Description: "Simulated homeplane devices of every kind, for end-to-end testing without hardware.",
		Version:     version.Version,
		Schemes:     []func(*runtime.Scheme) error{apis.AddToScheme},
		Setup: func(a bootstrap.SetupArgs) error {
			// The store is the whole "device side": the seeder fills it
			// from the ClusterProviderConfig, MR writes echo into it, and
			// ConfigMap injections mutate it.
			store := nop.NewStore()
			if err := a.Manager.Add(nop.NewSeeder(a.Manager.GetClient(), store, a.Logger.WithValues("component", "seeder"))); err != nil {
				return err
			}
			if err := a.Manager.Add(nop.NewTicker(store)); err != nil {
				return err
			}

			publisher := hpdra.NewPublisher(a.Manager.GetClient(), dra.Driver, dra.Inventory(store), a.Logger.WithValues("component", "dra"), hpdra.PublisherOptions{})
			if err := a.Manager.Add(publisher); err != nil {
				return err
			}

			nudger, err := nopctrl.SetupGated(a.Manager, a.Options, store)
			if err != nil {
				return err
			}
			store.OnChange(func() {
				publisher.Trigger()
				nudger.All()
			})
			// The fleet is tiny: nudging every claim on one device's
			// change is cheaper than tracking slice device names here.
			store.OnDevice(func(string) { nudger.All() })
			return nil
		},
	})
}
