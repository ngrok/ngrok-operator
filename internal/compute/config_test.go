package compute

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestComputeConfiguration(t *testing.T) {
	c := Config{Mode: Disabled}
	require.NoError(t, c.Validate("op"))
	require.Nil(t, c.RegistrationMetadata())
	c.Mode = Poll
	for _, base := range []string{"", "/relative", "https://user@compute.example", "https://compute.example?x=y"} {
		c.BaseURL = base
		require.Error(t, c.Validate("op"), base)
	}
	c.BaseURL = "https://compute.example"
	require.NoError(t, c.Validate("op"))
	require.Nil(t, c.RegistrationMetadata().RemoteAccess)
	c.ReplicaNamespace = "apps"
	require.Error(t, c.Validate("op"))
	c.Mode = RemoteAccess
	require.NoError(t, c.Validate("op"))
	for _, ns := range []string{"", "op", "a.b"} {
		c.ReplicaNamespace = ns
		require.Error(t, c.Validate("op"), ns)
	}
	c.Mode = "unknown"
	require.Error(t, c.Validate("op"))
}
