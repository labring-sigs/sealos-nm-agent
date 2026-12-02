package classifier

import (
	"testing"

	"github.com/dinoallo/sealos-networkmanager-agent/internal/conf"
	"github.com/dinoallo/sealos-networkmanager-agent/modules"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestClassifier(t *testing.T) *RawTrafficClassifier {
	t.Helper()
	c, err := NewRawTrafficClassifer(RawTrafficClassifierParams{
		ClassifierConfig: conf.NewClassifierConfig(),
	})
	require.NoError(t, err)
	return c
}

func TestGatewayPodAddrLifecycle(t *testing.T) {
	c := newTestClassifier(t)

	_, ok, err := c.GetGatewayPodPolicies("10.0.0.2")
	require.NoError(t, err)
	assert.False(t, ok)

	policies := []modules.GatewayPodPolicy{{RequireExposedPort: true}}
	require.NoError(t, c.RegisterGatewayPod("10.0.0.2", policies))
	got, ok, err := c.GetGatewayPodPolicies("10.0.0.2")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Len(t, got, 1)

	// unregistering the pod clears the gateway state as well
	require.NoError(t, c.UnregisterPod("10.0.0.2"))
	_, ok, err = c.GetGatewayPodPolicies("10.0.0.2")
	require.NoError(t, err)
	assert.False(t, ok, "an address that is no longer a pod must not stay a gateway pod")
}

func TestRegisterGatewayPodEmptyClears(t *testing.T) {
	c := newTestClassifier(t)
	require.NoError(t, c.RegisterGatewayPod("10.0.0.2", []modules.GatewayPodPolicy{{RequireExposedPort: true}}))

	require.NoError(t, c.RegisterGatewayPod("10.0.0.2", nil))
	_, ok, err := c.GetGatewayPodPolicies("10.0.0.2")
	require.NoError(t, err)
	assert.False(t, ok)
}
