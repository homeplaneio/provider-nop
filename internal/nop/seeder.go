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
	"context"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"

	"github.com/homeplane-io/provider-nop/apis/v1alpha1"
)

// seedInterval is how often the fleet is re-read from the cluster
// provider configs. The Seed call is change-detected, so a quiet config
// costs nothing.
const seedInterval = 10 * time.Second

// A Seeder keeps the fleet in sync with the ClusterProviderConfigs: the
// homeplane Integration writes its connection block into one, so the
// simulated devices are declared right on the Integration.
type Seeder struct {
	kube  client.Client
	store *Store
	log   logging.Logger
}

// NewSeeder returns a Seeder filling the store through the given client.
func NewSeeder(kube client.Client, store *Store, log logging.Logger) *Seeder {
	return &Seeder{kube: kube, store: store, log: log}
}

// Start runs the seed loop until the context ends (manager.Runnable).
func (s *Seeder) Start(ctx context.Context) error {
	s.seed(ctx)
	t := time.NewTicker(seedInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			s.seed(ctx)
		}
	}
}

// seed unions every ClusterProviderConfig's fleet (first spec wins on a
// duplicated address) and replaces the store's fleet. No config yet means
// no devices — the publisher's never-wipe rule keeps any already
// published slices meanwhile.
func (s *Seeder) seed(ctx context.Context) {
	list := &v1alpha1.ClusterProviderConfigList{}
	if err := s.kube.List(ctx, list); err != nil {
		s.log.Debug("cannot list ClusterProviderConfigs", "error", err)
		return
	}

	var specs []SeedSpec
	seen := map[string]bool{}
	for i := range list.Items {
		fleet, err := FleetFromConfig(list.Items[i].Spec)
		if err != nil {
			s.log.Info("invalid device fleet", "clusterproviderconfig", list.Items[i].Name, "error", err)
			continue
		}
		for _, spec := range fleet {
			if seen[spec.Address] {
				continue
			}
			seen[spec.Address] = true
			specs = append(specs, spec)
		}
	}
	if len(list.Items) == 0 {
		return
	}
	s.store.Seed(specs)
}

// A Ticker drives the store's simulated countdowns at one-second
// resolution (manager.Runnable).
type Ticker struct {
	store *Store
}

// NewTicker returns a Ticker over the store.
func NewTicker(store *Store) *Ticker { return &Ticker{store: store} }

// Start runs the tick loop until the context ends.
func (t *Ticker) Start(ctx context.Context) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			t.store.Tick()
		}
	}
}
