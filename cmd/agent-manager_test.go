package cmd

import (
	"testing"

	"github.com/ngrok/ngrok-operator/internal/compute"
	"github.com/stretchr/testify/require"
)

func TestAgentWatchNamespaces(t *testing.T) {
	opts := agentManagerOpts{namespace: "op", computeMode: compute.RemoteAccess, computeReplicaNamespace: "replicas", watchNamespace: "apps"}
	got, err := opts.watchNamespaces()
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Contains(t, got, "replicas")
	opts.enableFeatureIngress = true
	got, err = opts.watchNamespaces()
	require.NoError(t, err)
	require.Contains(t, got, "apps")
	require.Contains(t, got, "replicas")
	opts.watchNamespace = ""
	got, err = opts.watchNamespaces()
	require.NoError(t, err)
	require.Nil(t, got, "cluster-wide Ingress must still see every namespace")
	opts.computeReplicaNamespace = ""
	_, err = opts.watchNamespaces()
	require.Error(t, err)
}

func TestPollerAgentWatchesReleaseNamespace(t *testing.T) {
	opts := agentManagerOpts{namespace: "op", computeMode: compute.Poll, watchNamespace: "apps"}
	watched, err := opts.watchNamespaces()
	require.NoError(t, err)
	require.Contains(t, watched, "op")
	require.NotContains(t, watched, "apps")
}
