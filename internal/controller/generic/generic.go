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

// Package generic reconciles every generated nop device kind with one
// external client: Observe copies the simulated device state into status,
// Update echoes the spec into the store, Create and Delete never touch
// anything. Semantics are "last writer wins" like the real providers: the
// spec is applied once per metadata.generation (tracked in
// status.atProvider.appliedGeneration), and injected device-side changes
// are reflected in status but never reverted.
package generic

import (
	"context"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/ratelimiter"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/homeplane-io/provider-nop/apis/v1alpha1"
	"github.com/homeplane-io/provider-nop/internal/controller/base"
	"github.com/homeplane-io/provider-nop/internal/nop"
)

const (
	errTrackPCUsage = "cannot track ProviderConfig usage"
	errNoDevice     = "no device address: set the crossplane.io/external-name annotation"
	errNotDevice    = "managed resource is not a nop Device"
)

// SetupGated adds one controller per generated device kind with
// safe-start support. All of them share the same untyped external client
// over the store; only the reconciled type differs.
func SetupGated(mgr ctrl.Manager, o controller.Options, store *nop.Store) error {
	for _, e := range v1alpha1.Devices {
		o.Gate.Register(func() {
			if err := setup(mgr, o, store, e); err != nil {
				panic(errors.Wrapf(err, "cannot setup %s controller", e.GroupKind))
			}
		}, e.GVK)
	}
	return nil
}

// setup adds a controller that reconciles one device kind.
func setup(mgr ctrl.Manager, o controller.Options, store *nop.Store, e v1alpha1.DeviceEntry) error {
	name := managed.ControllerName(e.GroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
			store: store,
		}),
		managed.WithLogger(o.Logger.WithValues("controller", name)),
		managed.WithPollInterval(o.PollInterval),
		managed.WithRecorder(event.NewAPIRecorder(mgr.GetEventRecorderFor(name))), //nolint:staticcheck // TODO(jbw976) Crossplane needs to update to the new events API, see https://github.com/crossplane/crossplane/issues/7152
	}

	if o.Features.Enabled(feature.EnableBetaManagementPolicies) {
		opts = append(opts, managed.WithManagementPolicies())
	}
	if o.MetricOptions != nil {
		opts = append(opts, managed.WithMetricRecorder(o.MetricOptions.MRMetrics))
	}
	// No per-kind MR state metrics recorders: 25 pollers add noise for
	// zero e2e value.

	r := managed.NewReconciler(mgr, resource.ManagedKind(e.GVK), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(e.New()).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
	store *nop.Store
}

// Connect validates the referenced provider config and tracks its usage.
func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(v1alpha1.Device)
	if !ok {
		return nil, errors.New(errNotDevice)
	}
	if err := c.usage.Track(ctx, cr); err != nil {
		return nil, errors.Wrap(err, errTrackPCUsage)
	}
	if _, err := base.ConfigFor(ctx, c.kube, cr); err != nil {
		return nil, err
	}
	return &external{store: c.store}, nil
}

type external struct {
	store *nop.Store
}

func (e *external) Observe(_ context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(v1alpha1.Device)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotDevice)
	}

	// Deleting the managed resource never touches the simulated device.
	if meta.WasDeleted(cr) {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	address := meta.GetExternalName(cr)
	if address == "" {
		return managed.ExternalObservation{}, errors.New(errNoDevice)
	}

	read, ok := e.store.Get(address)
	if !ok {
		// Not (yet) seeded: Synced=False, retried with backoff. Not
		// reported as gone — a seeding race must not make the device look
		// like it needs creating.
		return managed.ExternalObservation{}, errors.Errorf("device %s not in the simulated fleet (yet)", address)
	}

	if err := cr.SetObserved(read.State); err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot set observation")
	}
	cr.SetConditions(xpv2.Available())

	desired, err := cr.Desired()
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot read desired state")
	}

	// Last writer wins: the resource is up to date unless the spec changed
	// since it was last applied. Injected device-side changes never make
	// the resource out of date.
	upToDate := len(desired) == 0 || cr.AppliedGeneration() == cr.GetGeneration()
	return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: upToDate}, nil
}

// Create is unreachable in practice: Observe only reports the resource as
// missing after deletion, where the reconciler skips Create.
func (e *external) Create(_ context.Context, _ resource.Managed) (managed.ExternalCreation, error) {
	return managed.ExternalCreation{}, nil
}

// Update applies the desired fields to the simulated device and records
// the applied generation. The write happens even when the device already
// reports the desired state: an on-write (re)arms or cancels the
// switch/light revert timer, so "already on" is not "up to date".
func (e *external) Update(_ context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(v1alpha1.Device)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotDevice)
	}

	if cr.AppliedGeneration() != cr.GetGeneration() {
		desired, err := cr.Desired()
		if err != nil {
			return managed.ExternalUpdate{}, errors.Wrap(err, "cannot read desired state")
		}
		if len(desired) > 0 {
			if err := e.store.Apply(meta.GetExternalName(cr), desired); err != nil {
				return managed.ExternalUpdate{}, err
			}
		}
	}
	cr.SetAppliedGeneration(cr.GetGeneration())
	return managed.ExternalUpdate{}, nil
}

// Delete is a no-op: deleting the managed resource does not touch the
// simulated device.
func (e *external) Delete(_ context.Context, _ resource.Managed) (managed.ExternalDelete, error) {
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
