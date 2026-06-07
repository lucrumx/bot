package moexbot

import (
	"fmt"
	"math"
	"time"

	"github.com/rs/zerolog"
)

// AlertType represents the type of spread alert.
type AlertType string

// Alert type constants for spread events.
const (
	AlertTypeInitial AlertType = "SPREAD_INITIAL" // first detection: spread >= threshold at startup
	AlertTypeChanged AlertType = "SPREAD_CHANGED" // spread changed by >= threshold since last report
	AlertTypeClosed  AlertType = "SPREAD_CLOSED"  // spread fell below closeThreshold
)

// SpreadAlert represents an alert about spread changes.
type SpreadAlert struct {
	InstrumentName string
	MOEXSymbol     string
	Type           AlertType
	CurrentSpread  float64
	PreviousSpread float64 // 0 for AlertTypeInitial and AlertTypeClosed
	Change         float64 // 0 for AlertTypeInitial and AlertTypeClosed
	ElapsedTime    time.Duration
	Timestamp      time.Time
}

// closeThreshold is the absolute spread % below which we consider the spread closed.
const closeThreshold = 0.1

type trackedSpread struct {
	reportedSpread float64
	reportedAt     time.Time
}

// SpreadDetector monitors spread changes and generates alerts.
// It compares the current spread to the last REPORTED spread (not last measured),
// so small oscillations below the threshold are ignored.
type SpreadDetector struct {
	tracked map[string]*trackedSpread // nil entry = not currently tracking
	logger  zerolog.Logger
}

// NewSpreadDetector creates a new spread change detector.
func NewSpreadDetector(logger zerolog.Logger) *SpreadDetector {
	return &SpreadDetector{
		tracked: make(map[string]*trackedSpread),
		logger:  logger,
	}
}

// Check evaluates the current spread and returns any triggered alerts.
// threshold: per-instrument minimum change (pp) to trigger a change alert.
func (d *SpreadDetector) Check(instrumentKey, displayName string, spread SpreadData, threshold float64) []SpreadAlert {
	var alerts []SpreadAlert
	now := time.Now()
	current := spread.SpreadPercent
	absSpread := math.Abs(current)

	tracked := d.tracked[instrumentKey]

	if tracked == nil {
		// Not currently tracking — only start if spread is already above threshold
		if absSpread >= threshold {
			d.tracked[instrumentKey] = &trackedSpread{
				reportedSpread: current,
				reportedAt:     now,
			}
			alerts = append(alerts, SpreadAlert{
				InstrumentName: displayName,
				MOEXSymbol:     spread.MOEXSymbol,
				Type:           AlertTypeInitial,
				CurrentSpread:  current,
				Timestamp:      now,
			})
		}
		return alerts
	}

	// Currently tracking — check if spread closed
	if absSpread < closeThreshold {
		d.tracked[instrumentKey] = nil
		alerts = append(alerts, SpreadAlert{
			InstrumentName: displayName,
			MOEXSymbol:     spread.MOEXSymbol,
			Type:           AlertTypeClosed,
			CurrentSpread:  current,
			Timestamp:      now,
		})
		return alerts
	}

	// Alert only when spread increases by at least threshold from the last reported level
	change := current - tracked.reportedSpread
	if change >= threshold {
		elapsed := now.Sub(tracked.reportedAt)
		prev := tracked.reportedSpread

		tracked.reportedSpread = current
		tracked.reportedAt = now

		alerts = append(alerts, SpreadAlert{
			InstrumentName: displayName,
			MOEXSymbol:     spread.MOEXSymbol,
			Type:           AlertTypeChanged,
			CurrentSpread:  current,
			PreviousSpread: prev,
			Change:         change,
			ElapsedTime:    elapsed,
			Timestamp:      now,
		})
	}

	return alerts
}

// LogAlerts logs the alerts to the console.
func (d *SpreadDetector) LogAlerts(alerts []SpreadAlert) {
	for _, alert := range alerts {
		switch alert.Type {
		case AlertTypeInitial:
			d.logger.Warn().
				Str("instrument", alert.InstrumentName).
				Msgf("⚠️ Spread detected: %.2f%%", alert.CurrentSpread)
		case AlertTypeChanged:
			d.logger.Warn().
				Str("instrument", alert.InstrumentName).
				Msgf("📈 Spread increased by %.2f%% (was %.2f%%, now %.2f%%, over %s)",
					alert.Change, alert.PreviousSpread, alert.CurrentSpread,
					formatElapsed(alert.ElapsedTime))
		case AlertTypeClosed:
			d.logger.Info().
				Str("instrument", alert.InstrumentName).
				Msgf("🔒 Spread closed (now %.2f%%)", alert.CurrentSpread)
		}
	}
}

func formatElapsed(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.0fs", d.Seconds())
	}
	if d < time.Hour {
		return fmt.Sprintf("%.0fm", d.Minutes())
	}
	return fmt.Sprintf("%.0fh", d.Hours())
}
