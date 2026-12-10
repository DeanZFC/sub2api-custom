//go:build unit

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadOpenAICapacityShedLongRetryAfterPolicy(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  string
		want string
	}{
		{name: "default", want: OpenAICapacityShedLongRetryAfterPolicyRetry},
		{name: "switch", env: OpenAICapacityShedLongRetryAfterPolicySwitch, want: OpenAICapacityShedLongRetryAfterPolicySwitch},
		{name: "retry", env: OpenAICapacityShedLongRetryAfterPolicyRetry, want: OpenAICapacityShedLongRetryAfterPolicyRetry},
		{name: "invalid", env: "wait"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetViperWithJWTSecret(t)
			t.Chdir(t.TempDir())
			t.Setenv("GATEWAY_OPENAI_CAPACITY_SHED_LONG_RETRY_AFTER_POLICY", tc.env)

			cfg, err := Load()
			if tc.want == "" {
				require.ErrorContains(t, err, "gateway.openai_capacity_shed_long_retry_after_policy must be one of: switch/retry")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, cfg.Gateway.OpenAICapacityShedLongRetryAfterPolicy)
		})
	}
}
