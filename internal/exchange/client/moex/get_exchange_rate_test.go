package moex

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_GetUSDRUBRate_Integration(t *testing.T) {
	if os.Getenv("INTEGRATION_TEST") != "1" {
		t.Skip("skip: set INTEGRATION_TEST=1 to run")
	}

	client := NewMOEXApiClient()
	ctx := t.Context()

	rate, err := client.GetUSDRUBRate(ctx)
	require.NoError(t, err, "Error getting USD/RUB rate")
	require.Greater(t, rate, 0.0, "Rate should be positive")
	require.Less(t, rate, 1000.0, "Rate should be reasonable (less than 1000)")

	t.Logf("USD/RUB rate: %.2f", rate)
}
