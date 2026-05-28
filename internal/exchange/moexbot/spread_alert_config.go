package moexbot

import "time"

// SpreadAlertConfig configures spread change detection and alerting.
type SpreadAlertConfig struct {
	// ChangeThresholdPercent is the minimum spread change (in percentage points) to trigger an alert.
	// For example, if threshold is 0.5, then a change from 0.1% to 0.6% or higher will trigger.
	ChangeThresholdPercent float64

	// TimeIntervals are the durations over which to check for spread changes.
	// For example, []time.Duration{10*time.Minute, 30*time.Minute, 1*time.Hour}
	TimeIntervals []time.Duration

	// SpreadCloseThresholdPercent is the absolute spread % below which we consider it "closed".
	// For example, if the threshold is 0.05, then spreads < 0.05% are considered closed.
	SpreadCloseThresholdPercent float64
}
