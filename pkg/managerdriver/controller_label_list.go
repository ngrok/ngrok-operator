// LEGACY-agentendpoint-kind / LEGACY-cloudendpoint-kind: delete this file at
// cleanup.

package managerdriver

import (
	"context"

	ngrokv1alpha1 "github.com/ngrok/ngrok-operator/api/ngrok/v1alpha1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// listLegacyAgentEndpointsForController lists the operator's deprecated
// ngrok.k8s.ngrok.com/v1alpha1 AgentEndpoints.
func (d *Driver) listLegacyAgentEndpointsForController(ctx context.Context, c client.Client) ([]ngrokv1alpha1.AgentEndpoint, error) {
	var l ngrokv1alpha1.AgentEndpointList
	if err := c.List(ctx, &l, d.controllerLabels.Selector()); err != nil {
		return nil, err
	}
	return l.Items, nil
}

// listLegacyCloudEndpointsForController lists the operator's deprecated
// ngrok.k8s.ngrok.com/v1alpha1 CloudEndpoints.
func (d *Driver) listLegacyCloudEndpointsForController(ctx context.Context, c client.Client) ([]ngrokv1alpha1.CloudEndpoint, error) {
	var l ngrokv1alpha1.CloudEndpointList
	if err := c.List(ctx, &l, d.controllerLabels.Selector()); err != nil {
		return nil, err
	}
	return l.Items, nil
}
