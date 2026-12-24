package services

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunCronJobAcknowledgesRetiredJob(t *testing.T) {
	t.Parallel()
	require.NoError(t, RunCronJob(t.Context(), "meal-plan-hold-reconcile"))
}
