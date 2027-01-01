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

// Package injection turns labeled ConfigMaps into simulated device
// events, the declarative test hook of provider-nop: a `kubectl patch` on
// a ConfigMap labeled nop.homeplane.io/device=<address> drives motion,
// button presses, sensor values and reachability without any network
// plumbing.
//
// Data keys (all ConfigMap values are strings):
//
//	state:     JSON object merged into the device's flat contract status
//	           fields, e.g. {"temperature": 18.5} on a sensor.
//	motion:    "true"/"false" — the motion sensor's live level. Sequence
//	           numbers stay with the provider: only a false->true
//	           transition bumps lastMotionSeq, so re-applies cannot
//	           double-fire rules.
//	event:     "<type>:<channel>:<nonce>", e.g. "short:1:abc" — queues one
//	           button event when the nonce changes.
//	press:     "<nonce>" — queues one doorbell press (camera kinds).
//	reachable: "true"/"false" — flips the Reachable claim condition.
package injection

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"

	"github.com/homeplaneio/homeplane-runtime/contract"

	"github.com/homeplane-io/provider-nop/internal/nop"
)

// LabelDevice marks a ConfigMap as an injection source for the simulated
// device whose address is the label value.
const LabelDevice = "nop.homeplane.io/device"

// Setup adds the injection controller. It is not gated: ConfigMaps exist
// on every cluster.
//
// RBAC: needs get/list/watch on configmaps.
func Setup(mgr ctrl.Manager, o controller.Options, store *nop.Store) error {
	r := &reconciler{
		kube:  mgr.GetClient(),
		store: store,
		log:   o.Logger.WithValues("controller", "nop/injection"),
	}
	labeled := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		_, ok := obj.GetLabels()[LabelDevice]
		return ok
	})
	return ctrl.NewControllerManagedBy(mgr).
		Named("nop-injection").
		WithOptions(o.ForControllerRuntime()).
		For(&corev1.ConfigMap{}, builder.WithPredicates(labeled)).
		Complete(r)
}

type reconciler struct {
	kube  client.Client
	store *nop.Store
	log   logging.Logger
}

func (r *reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	cm := &corev1.ConfigMap{}
	if err := r.kube.Get(ctx, req.NamespacedName, cm); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	address := cm.Labels[LabelDevice]
	if address == "" {
		return ctrl.Result{}, nil
	}

	inj, err := parse(cm.Data)
	if err != nil {
		// Malformed test input: log, don't retry — the next edit
		// reconciles again.
		r.log.Info("ignoring malformed injection", "configmap", req.NamespacedName, "error", err)
		return ctrl.Result{}, nil
	}

	changed, err := r.store.Inject(address, inj)
	if err != nil {
		// The device may not be seeded yet; the edit is retried.
		return ctrl.Result{}, err
	}
	if changed {
		r.log.Debug("injected", "configmap", req.NamespacedName, "device", address)
	}
	return ctrl.Result{}, nil
}

// parse builds the store injection from the ConfigMap data keys.
func parse(data map[string]string) (nop.Injection, error) {
	inj := nop.Injection{}

	if raw, ok := data["state"]; ok && raw != "" {
		state := contract.Data{}
		if err := json.Unmarshal([]byte(raw), &state); err != nil {
			return inj, errors.Wrap(err, "state is not a JSON object")
		}
		inj.State = state
	}
	for _, key := range []string{"motion", "reachable"} {
		raw, ok := data[key]
		if !ok || raw == "" {
			continue
		}
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return inj, errors.Wrapf(err, "%s is not a boolean", key)
		}
		if key == "motion" {
			inj.Motion = &v
		} else {
			inj.Reachable = &v
		}
	}
	if raw, ok := data["event"]; ok && raw != "" {
		parts := strings.SplitN(raw, ":", 3)
		if len(parts) != 3 {
			return inj, errors.Errorf("event %q is not <type>:<channel>:<nonce>", raw)
		}
		channel, err := strconv.Atoi(parts[1])
		if err != nil {
			return inj, errors.Wrap(err, "event channel is not a number")
		}
		inj.Event = &nop.Event{Type: parts[0], Channel: channel}
		inj.EventNonce = raw
	}
	if raw, ok := data["press"]; ok && raw != "" {
		inj.Press = &raw
	}
	return inj, nil
}
