package conf

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitGlobalConfigDefaultGatewayPods(t *testing.T) {
	// Default config ships rules for the higress gateway and devbox sshgate.
	cfg := NewClassifierConfig()
	require.Len(t, cfg.GatewayPods, 2)

	assert.Equal(t, "higress-system", cfg.GatewayPods[0].Namespace)
	assert.Equal(t, map[string]string{"app": "higress-gateway"}, cfg.GatewayPods[0].Labels)
	assert.True(t, cfg.GatewayPods[0].ShouldRequireExposedPort())
	assert.Empty(t, cfg.GatewayPods[0].SrcPorts)

	assert.Equal(t, "devbox-system", cfg.GatewayPods[1].Namespace)
	assert.Equal(t, map[string]string{"app.kubernetes.io/name": "sshgate"}, cfg.GatewayPods[1].Labels)
	assert.False(t, cfg.GatewayPods[1].ShouldRequireExposedPort())
	assert.Equal(t, []uint32{22}, cfg.GatewayPods[1].SrcPorts)

	for _, rule := range cfg.GatewayPods {
		require.NoError(t, rule.Validate())
	}
}

func TestGatewayPodRulesParseYAML(t *testing.T) {
	t.Setenv("CLS_GATEWAY_PODS", `
- namespace: higress-system
  labels:
    app: higress-gateway
    tier: edge
- namespace: devbox-system
  labels:
    app.kubernetes.io/name: sshgate
  requireExposedPort: false
  srcPorts:
    - 22
    - 2222
- labels:
    custom: gw
`)
	cfg, err := InitGlobalConfig()
	require.NoError(t, err)
	require.Len(t, cfg.GatewayPods, 3)

	assert.Equal(t, "higress-system", cfg.GatewayPods[0].Namespace)
	assert.Equal(t, map[string]string{"app": "higress-gateway", "tier": "edge"}, cfg.GatewayPods[0].Labels)
	assert.True(t, cfg.GatewayPods[0].ShouldRequireExposedPort())

	assert.Equal(t, "devbox-system", cfg.GatewayPods[1].Namespace)
	assert.Equal(t, map[string]string{"app.kubernetes.io/name": "sshgate"}, cfg.GatewayPods[1].Labels)
	assert.False(t, cfg.GatewayPods[1].ShouldRequireExposedPort())
	assert.Equal(t, []uint32{22, 2222}, cfg.GatewayPods[1].SrcPorts)

	assert.Empty(t, cfg.GatewayPods[2].Namespace)
	assert.Equal(t, map[string]string{"custom": "gw"}, cfg.GatewayPods[2].Labels)
	assert.True(t, cfg.GatewayPods[2].ShouldRequireExposedPort())
}

func TestGatewayPodRulesParseJSON(t *testing.T) {
	t.Setenv("CLS_GATEWAY_PODS", `[{"namespace":"ingress","labels":{"app":"higress-gateway"}},{"namespace":"devbox-system","labels":{"app.kubernetes.io/name":"sshgate"},"requireExposedPort":false,"srcPorts":[22]}]`)

	cfg, err := InitGlobalConfig()
	require.NoError(t, err)
	require.Len(t, cfg.GatewayPods, 2)
	assert.Equal(t, "ingress", cfg.GatewayPods[0].Namespace)
	assert.True(t, cfg.GatewayPods[0].ShouldRequireExposedPort())
	assert.False(t, cfg.GatewayPods[1].ShouldRequireExposedPort())
	assert.Equal(t, []uint32{22}, cfg.GatewayPods[1].SrcPorts)
}

func TestGatewayPodRulesExplicitEmptyClearsDefaults(t *testing.T) {
	// Only an explicit "[]" disables gateway accounting entirely.
	t.Setenv("CLS_GATEWAY_PODS", "[]")
	cfg, err := InitGlobalConfig()
	require.NoError(t, err)
	assert.Empty(t, cfg.GatewayPods)
}

func TestGatewayPodRulesUnsetOrBlankKeepDefaults(t *testing.T) {
	// Unset and blank values (including whitespace-only, e.g. an empty YAML
	// block scalar in a ConfigMap) mean "not configured" and must keep the
	// built-in default rules.
	for _, raw := range []string{"", "   ", "\n\t"} {
		t.Run("raw="+raw, func(t *testing.T) {
			if raw == "" {
				require.NoError(t, os.Unsetenv("CLS_GATEWAY_PODS"))
			} else {
				t.Setenv("CLS_GATEWAY_PODS", raw)
			}
			cfg, err := InitGlobalConfig()
			require.NoError(t, err)
			assert.Len(t, cfg.GatewayPods, len(NewClassifierConfig().GatewayPods))
		})
	}
}

func TestGatewayPodRulesParseComments(t *testing.T) {
	// Mirrors the ConfigMap example: the env value is the block scalar's
	// content, so it may carry comments and indented list items.
	t.Setenv("CLS_GATEWAY_PODS", `# comment line
- namespace: higress-system # trailing comment
  labels:
    app: higress-gateway
`)
	cfg, err := InitGlobalConfig()
	require.NoError(t, err)
	require.Len(t, cfg.GatewayPods, 1)
	assert.Equal(t, map[string]string{"app": "higress-gateway"}, cfg.GatewayPods[0].Labels)
}

func TestGatewayPodRulesPortBoundary(t *testing.T) {
	t.Setenv("CLS_GATEWAY_PODS", `[{"labels":{"app":"x"},"srcPorts":[1,65535]}]`)
	cfg, err := InitGlobalConfig()
	require.NoError(t, err)
	assert.Equal(t, []uint32{1, 65535}, cfg.GatewayPods[0].SrcPorts)
}

func TestGatewayPodRulesValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{
			name: "missing labels",
			raw:  `- namespace: higress-system`,
		},
		{
			name: "empty labels map",
			raw:  `[{"namespace":"higress-system","labels":{}}]`,
		},
		{
			name: "empty label key",
			raw:  `[{"labels":{"":"val"}}]`,
		},
		{
			name: "unknown field rejected",
			raw:  `[{"namespace":"higress-system","labels":{"app":"gw"},"requireExposePort":false}]`,
		},
		{
			name: "port zero rejected",
			raw:  `[{"labels":{"app":"sshgate"},"requireExposedPort":false,"srcPorts":[0]}]`,
		},
		{
			name: "port above 65535 rejected",
			raw:  `[{"labels":{"app":"sshgate"},"requireExposedPort":false,"srcPorts":[70000]}]`,
		},
		{
			name: "malformed yaml",
			raw:  `[not valid`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CLS_GATEWAY_PODS", tc.raw)
			_, err := InitGlobalConfig()
			require.Error(t, err)
		})
	}
}
