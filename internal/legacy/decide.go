package legacy

import "sigs.k8s.io/controller-runtime/pkg/client"

// The 1.0 migration assumption
//
// Upgrading to 1.0 requires that every legacy object was migrated on 0.25: it
// has an ngrok.com/v1 twin with the same namespace and name, and for kinds
// with a remote ngrok ID (CloudEndpoint, Domain, IPPolicy, KubernetesOperator)
// that twin already holds the legacy object's status.id. The upgrade guide
// (docs/upgrading-to-1.0.md, "Before you upgrade: migrate every legacy object
// while on 0.25") makes this a requirement; code does not enforce it.
//
// So in 1.0 a legacy object no longer owns anything: the ID lives on its v1
// twin. Removing the ngrok finalizers is safe whether the object is live or
// being deleted, and the sweeper never needs to read the object's status or
// its twin. 0.25 could not assume this, which is why its pair reconcilers
// wait for the twin to adopt the ID before releasing a deleting legacy object
// (twin rules 3 and 5 in specs/crd-group-migration.md). If the assumption is
// broken, a legacy object deleted before its twin adopted the ID takes that
// ID with it, and its ngrok resource is left in place, unmanaged.

// action is what the sweeper does with one legacy object.
type action int

const (
	// actionNone leaves the object alone: it carries no ngrok finalizer.
	actionNone action = iota
	// actionRelease removes the ngrok finalizers.
	actionRelease
)

// decide picks the sweeper's action for one legacy object. Under the 1.0
// migration assumption above, only the finalizers matter: a deleting object
// is released exactly like a live one.
func decide(obj client.Object) action {
	if hasNgrokFinalizer(obj) {
		return actionRelease
	}
	return actionNone
}
