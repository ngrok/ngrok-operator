package legacy

// action is what the sweeper does with one legacy object.
type action int

const (
	// actionNone leaves the object alone: it carries no ngrok finalizer.
	actionNone action = iota
	// actionRelease removes the ngrok finalizers.
	actionRelease
	// actionReleaseOrphan removes the ngrok finalizers of a deleting object
	// whose remote resource no v1 twin holds. The remote resource is left in
	// place, so the release is logged with its ID.
	actionReleaseOrphan
	// actionWaitForTwin requeues: the v1 twin exists but has not adopted the
	// remote ID yet, and releasing now would let the legacy object vanish
	// before it does.
	actionWaitForTwin
)

func (a action) String() string {
	switch a {
	case actionNone:
		return "none"
	case actionRelease:
		return "release"
	case actionReleaseOrphan:
		return "release-orphan"
	case actionWaitForTwin:
		return "wait-for-twin"
	default:
		return "unknown"
	}
}

// objectState is everything decide needs to know about one legacy object and
// its v1 twin, as plain values.
type objectState struct {
	// hasNgrokFinalizer is true when the object carries ngrok.com/finalizer or
	// k8s.ngrok.com/finalizer.
	hasNgrokFinalizer bool
	// deleting is true when the object has a deletionTimestamp.
	deleting bool
	// hasRemoteIDKind is true when the kind stores a remote ngrok ID in
	// status.id.
	hasRemoteIDKind bool
	// legacyID is the legacy object's status.id. Only read for deleting
	// objects of a kind with a remote ID.
	legacyID string
	// twinExists is true when the v1 twin (same namespace/name) exists, or
	// cannot be read because access is forbidden (fail closed).
	twinExists bool
	// twinID is the v1 twin's status.id.
	twinID string
}

// decide picks the sweeper's action for one legacy object. It follows the
// "Reconcile decision" table in the K8SOP-365 plan.
//
// A live object is released at once: removing a finalizer leaves status.id in
// place, so the v1 twin (or late adoption) can still read the ID. Only a
// deleting object disappears when released, so only it waits for the v1 twin
// to hold the ID first.
func decide(s objectState) action {
	switch {
	case !s.hasNgrokFinalizer:
		return actionNone
	case !s.deleting:
		return actionRelease
	case !s.hasRemoteIDKind:
		return actionRelease
	case s.legacyID == "":
		return actionRelease
	case !s.twinExists:
		return actionReleaseOrphan
	case s.twinID == "":
		return actionWaitForTwin
	default:
		return actionRelease
	}
}
