/*
MIT License

Copyright (c) 2022 ngrok, Inc.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package ngrok

import (
	"context"
	"errors"
	"fmt"

	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/go-logr/logr"
	"github.com/ngrok/ngrok-api-go/v9"
	commonv1alpha1 "github.com/ngrok/ngrok-operator/api/common/v1alpha1"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller"
	"github.com/ngrok/ngrok-operator/internal/ngrokapi"
)

const (
	IPPolicyRuleActionAllow = "allow"
	IPPolicyRuleActionDeny  = "deny"
)

// IPPolicyReconciler reconciles a IPPolicy object
type IPPolicyReconciler struct {
	client.Client

	Log      logr.Logger
	Scheme   *runtime.Scheme
	Recorder events.EventRecorder

	IPPoliciesClient    ngrokapi.IPPoliciesClient
	IPPolicyRulesClient ngrokapi.IPPolicyRulesClient
	DrainState          controller.DrainState

	controller *controller.BaseController[*ngrokv1.IPPolicy]
}

// SetupWithManager sets up the controller with the Manager.
func (r *IPPolicyReconciler) SetupWithManager(mgr ctrl.Manager) error {
	if r.IPPoliciesClient == nil {
		return errors.New("IPPoliciesClient must be set")
	}
	if r.IPPolicyRulesClient == nil {
		return errors.New("IPPolicyRulesClient must be set")
	}

	r.controller = &controller.BaseController[*ngrokv1.IPPolicy]{
		Kube:       r.Client,
		Log:        r.Log,
		Recorder:   r.Recorder,
		DrainState: r.DrainState,

		StatusID: func(cr *ngrokv1.IPPolicy) string { return cr.Status.ID },
		Create:   r.create,
		Update:   r.update,
		Delete:   r.delete,
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&ngrokv1.IPPolicy{}, builder.WithPredicates(
			predicate.Or(
				predicate.AnnotationChangedPredicate{},
				predicate.GenerationChangedPredicate{},
			),
		)).
		Complete(r)
}

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.14.1/pkg/reconcile
func (r *IPPolicyReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return r.controller.Reconcile(ctx, req, new(ngrokv1.IPPolicy))
}

func (r *IPPolicyReconciler) create(ctx context.Context, policy *ngrokv1.IPPolicy) error {
	remotePolicy, err := r.IPPoliciesClient.Create(ctx, &ngrok.IPPolicyCreate{
		Description: policy.Spec.Description,
		Metadata:    commonv1alpha1.MetadataAPIString(commonv1alpha1.MetadataFromMap(policy.Spec.Metadata)),
	})
	if err != nil {
		setIPPolicyCreatedCondition(policy, false, ngrokv1.IPPolicyReasonCreationFailed, err.Error())
		return r.controller.ReconcileStatus(ctx, policy, err)
	}

	policy.Status.ID = remotePolicy.ID
	setIPPolicyCreatedCondition(policy, true, ngrokv1.IPPolicyReasonCreated, "IP Policy successfully created")

	err = r.createOrUpdateIPPolicyRules(ctx, policy)

	calculateIPPolicyReadyCondition(policy)

	return r.controller.ReconcileStatus(ctx, policy, err)
}

func (r *IPPolicyReconciler) update(ctx context.Context, policy *ngrokv1.IPPolicy) error {
	remotePolicy, err := r.IPPoliciesClient.Get(ctx, policy.Status.ID)
	if err != nil {
		if ngrok.IsNotFound(err) {
			policy.Status = ngrokv1.IPPolicyStatus{} // Clear status so we recreate
		} else {
			setIPPolicyCreatedCondition(policy, false, ngrokv1.IPPolicyReasonCreationFailed, err.Error())
			setIPPolicyRulesConfiguredCondition(policy, false, ngrokv1.IPPolicyReasonCreationFailed, err.Error())
			setIPPolicyReadyCondition(policy, false, ngrokv1.IPPolicyReasonCreationFailed, err.Error())
		}

		return r.controller.ReconcileStatus(ctx, policy, err)
	}

	// If we found the remote policy, set the Created condition to true
	// if it was not already set.
	setIPPolicyCreatedCondition(policy, true, ngrokv1.IPPolicyReasonCreated, "IP Policy already exists")

	if remotePolicy.Description != policy.Spec.Description ||
		remotePolicy.Metadata != commonv1alpha1.MetadataAPIString(commonv1alpha1.MetadataFromMap(policy.Spec.Metadata)) {
		r.Recorder.Eventf(policy, nil, v1.EventTypeNormal, "Updating", "Update", fmt.Sprintf("Updating IPPolicy %s", policy.Name))
		_, err := r.IPPoliciesClient.Update(ctx, &ngrok.IPPolicyUpdate{
			ID:          policy.Status.ID,
			Description: new(policy.Spec.Description),
			Metadata:    new(commonv1alpha1.MetadataAPIString(commonv1alpha1.MetadataFromMap(policy.Spec.Metadata))),
		})
		if err != nil {
			setIPPolicyReadyCondition(policy, false, ngrokv1.IPPolicyReasonCreationFailed, err.Error())
			return r.controller.ReconcileStatus(ctx, policy, err)
		}
		r.Recorder.Eventf(policy, nil, v1.EventTypeNormal, "Updated", "Update", fmt.Sprintf("Updated IPPolicy %s", policy.Name))
	}

	err = r.createOrUpdateIPPolicyRules(ctx, policy)

	calculateIPPolicyReadyCondition(policy)

	return r.controller.ReconcileStatus(ctx, policy, err)
}

func (r *IPPolicyReconciler) delete(ctx context.Context, policy *ngrokv1.IPPolicy) error {
	err := r.IPPoliciesClient.Delete(ctx, policy.Status.ID)
	if err == nil || ngrok.IsNotFound(err) {
		policy.Status.ID = ""
	}
	return err
}

func (r *IPPolicyReconciler) createOrUpdateIPPolicyRules(ctx context.Context, policy *ngrokv1.IPPolicy) error {
	log := ctrl.LoggerFrom(ctx)

	remoteRules, err := r.getRemotePolicyRules(ctx, policy.Status.ID)
	if err != nil {
		return err
	}

	if len(remoteRules) == 0 {
		setIPPolicyRulesConfiguredCondition(policy, false, ngrokv1.IPPolicyReasonRulesConfigurationError, "No rules configured for IP Policy")
	}

	iter := newIPPolicyDiff(policy.Status.ID, remoteRules, policy.Spec.Rules)

	setConditionsBasedOnErr := func(err error) {
		if err == nil {
			return
		}

		if ngrok.IsErrorCode(err, ngrokapi.NgrokOpErrInvalidCIDR.Code) {
			setIPPolicyRulesConfiguredCondition(policy, false, ngrokv1.IPPolicyReasonInvalidCIDR, err.Error())
			setIPPolicyReadyCondition(policy, false, ngrokv1.IPPolicyReasonInvalidCIDR, err.Error())
			return
		}

		setIPPolicyRulesConfiguredCondition(policy, false, ngrokv1.IPPolicyReasonRulesConfigurationError, err.Error())
		setIPPolicyReadyCondition(policy, false, ngrokv1.IPPolicyReasonRulesConfigurationError, err.Error())
	}

	for iter.Next() {
		for _, d := range iter.NeedsDelete() {
			log.V(3).Info("Deleting IP Policy Rule", "id", d.ID, "policy.id", policy.Status.ID, "cidr", d.CIDR, "action", d.Action)
			if err := r.IPPolicyRulesClient.Delete(ctx, d.ID); err != nil {
				setConditionsBasedOnErr(err)
				return err
			}
			log.V(3).Info("Deleted IP Policy Rule", "id", d.ID)
		}

		for _, c := range iter.NeedsCreate() {
			log.V(3).Info("Creating IP Policy Rule", "policy.id", policy.Status.ID, "cidr", c.CIDR, "action", c.Action)
			rule, err := r.IPPolicyRulesClient.Create(ctx, c)
			if err != nil {
				setConditionsBasedOnErr(err)
				return err
			}
			log.V(3).Info("Created IP Policy Rule", "id", rule.ID, "policy.id", policy.Status.ID, "cidr", rule.CIDR, "action", rule.Action)
		}

		for _, u := range iter.NeedsUpdate() {
			log.V(3).Info("Updating IP Policy Rule", "id", u.ID, "policy.id", policy.Status.ID, "cidr", u.CIDR, "metadata", u.Metadata, "description", u.Description)
			rule, err := r.IPPolicyRulesClient.Update(ctx, u)
			if err != nil {
				setConditionsBasedOnErr(err)
				return err
			}
			log.V(3).Info("Updated IP Policy Rule", "id", rule.ID, "policy.id", policy.Status.ID)
		}
	}

	setIPPolicyRulesConfiguredCondition(policy, true, ngrokv1.IPPolicyReasonRulesConfigured, "All rules configured for IP Policy")
	return nil
}

func (r *IPPolicyReconciler) getRemotePolicyRules(ctx context.Context, policyID string) ([]*ngrok.IPPolicyRule, error) {
	iter := r.IPPolicyRulesClient.List(&ngrok.FilteredPaging{})
	rules := make([]*ngrok.IPPolicyRule, 0)

	for iter.Next(ctx) {
		rule := iter.Item()
		// Filter to only rules that contain this policy ID
		if rule.IPPolicy.ID == policyID {
			rules = append(rules, rule)
		}
	}

	return rules, iter.Err()
}

// IPPolicyDiff represents the diff between the remote and spec rules for an IPPolicy.
// From the ngrok docs:
//
//	"IP Restrictions allow you to attach one or more IP policies to the route.
//	 If multiple IP policies are attached, a connection will be allowed only if
//	 its source IP matches at least one policy with an 'allow' action and
//	 does not match any policy with a 'deny' action."
//
// This provides an iterator of the rules that need to be created,updated, and deleted in order to update the remote securely.
type IPPolicyDiff struct {
	idx int

	policyID string

	remoteDeny  map[string]*ngrok.IPPolicyRule
	remoteAllow map[string]*ngrok.IPPolicyRule
	specDeny    map[string]ngrokv1.IPPolicyRule
	specAllow   map[string]ngrokv1.IPPolicyRule

	creates []*ngrok.IPPolicyRuleCreate
	deletes []*ngrok.IPPolicyRule
	updates []*ngrok.IPPolicyRuleUpdate
}

func newIPPolicyDiff(policyID string, remote []*ngrok.IPPolicyRule, spec []ngrokv1.IPPolicyRule) *IPPolicyDiff {
	diff := &IPPolicyDiff{
		policyID:    policyID,
		remoteDeny:  make(map[string]*ngrok.IPPolicyRule),
		remoteAllow: make(map[string]*ngrok.IPPolicyRule),
		specDeny:    make(map[string]ngrokv1.IPPolicyRule),
		specAllow:   make(map[string]ngrokv1.IPPolicyRule),
	}

	// Group the remote rules by their CIDR
	for _, rule := range remote {
		if rule.Action == IPPolicyRuleActionDeny {
			diff.remoteDeny[rule.CIDR] = rule
		} else {
			diff.remoteAllow[rule.CIDR] = rule
		}
	}

	// Group the spec rules by their CIDR
	for _, rule := range spec {
		if rule.Action == IPPolicyRuleActionDeny {
			diff.specDeny[rule.CIDR] = rule
		} else {
			diff.specAllow[rule.CIDR] = rule
		}
	}

	return diff
}

func (d *IPPolicyDiff) Next() bool {
	defer func() { d.idx++ }()

	// Reset the diff
	d.creates = make([]*ngrok.IPPolicyRuleCreate, 0)
	d.deletes = make([]*ngrok.IPPolicyRule, 0)
	d.updates = make([]*ngrok.IPPolicyRuleUpdate, 0)

	switch d.idx {
	case 0: // Create all new deny rules that don't exist in the remote with a matching CIDR.
		for cidr, rule := range d.specDeny {
			if !d.existsInRemote(cidr) {
				d.creates = append(d.creates, d.createRule(rule))
			}
		}
		return true
	case 1: // Delete any allow rules with matching CIDRs that will be changing to deny rules. Then create the deny rules.
		for cidr, rule := range d.specDeny {
			if _, ok := d.remoteAllow[cidr]; ok {
				d.deletes = append(d.deletes, d.remoteAllow[cidr])
				d.creates = append(d.creates, d.createRule(rule))
			}
		}
		return true
	case 2: // Delete any deny rules with matching CIDRs that will be changing to allow rules. Then create the allow rules.
		for cidr, rule := range d.specAllow {
			if _, ok := d.remoteDeny[cidr]; ok {
				d.deletes = append(d.deletes, d.remoteDeny[cidr])
				d.creates = append(d.creates, d.createRule(rule))
			}
		}
		return true
	case 3: // Create all new allow rules that don't exist in the remote with a matching CIDR.
		for cidr, rule := range d.specAllow {
			if !d.existsInRemote(cidr) {
				d.creates = append(d.creates, d.createRule(rule))
			}
		}
		return true
	case 4: // Delete any remaining rules that are not in the spec.
		for cidr, rule := range d.remoteAllow {
			if !d.existsInSpec(cidr) {
				d.deletes = append(d.deletes, rule)
			}
		}
		for cidr, rule := range d.remoteDeny {
			if !d.existsInSpec(cidr) {
				d.deletes = append(d.deletes, rule)
			}
		}
		return true
	case 5: // Update any rules that exist in the spec and remote but have only different metadata/description.
		for cidr, rule := range d.specAllow {
			if remoteRule, ok := d.remoteAllow[cidr]; ok {
				d.addUpdateIfNeeded(rule, remoteRule)
			}
		}
		for cidr, rule := range d.specDeny {
			if remoteRule, ok := d.remoteDeny[cidr]; ok {
				d.addUpdateIfNeeded(rule, remoteRule)
			}
		}
		return true
	default:
	}

	return false
}

func (d *IPPolicyDiff) NeedsCreate() []*ngrok.IPPolicyRuleCreate {
	return d.creates
}

func (d *IPPolicyDiff) NeedsDelete() []*ngrok.IPPolicyRule {
	return d.deletes
}

func (d *IPPolicyDiff) NeedsUpdate() []*ngrok.IPPolicyRuleUpdate {
	return d.updates
}

// existsInSpec returns true if the CIDR exists in the spec for either an allow or deny rule.
func (d *IPPolicyDiff) existsInSpec(cidr string) bool {
	_, okDeny := d.specDeny[cidr]
	_, okAllow := d.specAllow[cidr]
	return okDeny || okAllow
}

// existsInRemote returns true if the CIDR exists in the remote for either an allow or deny rule.
func (d *IPPolicyDiff) existsInRemote(cidr string) bool {
	_, okDeny := d.remoteDeny[cidr]
	_, okAllow := d.remoteAllow[cidr]
	return okDeny || okAllow
}

func (d *IPPolicyDiff) createRule(rule ngrokv1.IPPolicyRule) *ngrok.IPPolicyRuleCreate {
	return &ngrok.IPPolicyRuleCreate{
		IPPolicyID:  d.policyID,
		CIDR:        rule.CIDR,
		Action:      new(rule.Action),
		Metadata:    commonv1alpha1.MetadataAPIString(commonv1alpha1.MetadataFromMap(rule.Metadata)),
		Description: rule.Description,
	}
}

func (d *IPPolicyDiff) addUpdateIfNeeded(rule ngrokv1.IPPolicyRule, remoteRule *ngrok.IPPolicyRule) {
	updatedNeeded := rule.CIDR == remoteRule.CIDR &&
		rule.Action == remoteRule.Action &&
		(commonv1alpha1.MetadataAPIString(commonv1alpha1.MetadataFromMap(rule.Metadata)) != remoteRule.Metadata || rule.Description != remoteRule.Description)
	if !updatedNeeded {
		return
	}

	d.updates = append(d.updates, &ngrok.IPPolicyRuleUpdate{
		ID:          remoteRule.ID,
		Metadata:    new(commonv1alpha1.MetadataAPIString(commonv1alpha1.MetadataFromMap(rule.Metadata))),
		Description: new(rule.Description),
		CIDR:        new(rule.CIDR),
	})
}
