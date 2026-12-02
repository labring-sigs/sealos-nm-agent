package classifier

import (
	"testing"

	"github.com/dinoallo/sealos-networkmanager-agent/api/structs"
	"github.com/dinoallo/sealos-networkmanager-agent/internal/conf"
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

func TestIngressProviderAddrLifecycle(t *testing.T) {
	c := newTestClassifier(t)

	isProvider, err := c.IsIngressProviderAddr("10.0.0.2")
	require.NoError(t, err)
	assert.False(t, isProvider)

	require.NoError(t, c.RegisterIngressProviderAddr("10.0.0.2"))
	isProvider, err = c.IsIngressProviderAddr("10.0.0.2")
	require.NoError(t, err)
	assert.True(t, isProvider)

	require.NoError(t, c.UnregisterIngressProviderAddr("10.0.0.2"))
	isProvider, err = c.IsIngressProviderAddr("10.0.0.2")
	require.NoError(t, err)
	assert.False(t, isProvider)
}

func TestUnregisterPodClearsIngressProviderAddr(t *testing.T) {
	c := newTestClassifier(t)
	require.NoError(t, c.RegisterPod("10.0.0.2", structs.PodMeta{Name: "gateway"}))
	require.NoError(t, c.RegisterIngressProviderAddr("10.0.0.2"))

	require.NoError(t, c.UnregisterPod("10.0.0.2"))

	isProvider, err := c.IsIngressProviderAddr("10.0.0.2")
	require.NoError(t, err)
	assert.False(t, isProvider, "an address that is no longer a pod must not stay an ingress provider")
}
