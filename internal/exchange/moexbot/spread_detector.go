package moexbot

import (
	"fmt"
	"math"
	"time"

	"github.com/rs/zerolog"
)

// SpreadAlert represents an alert about spread changes.
type SpreadAlert struct {
	InstrumentName string
	Type           AlertType
	Message        string
	CurrentSpread  float64
	PreviousSpread float64
	Change         float64
	TimeInterval   time.Duration
	Timestamp      time.Time
}

// AlertType represents the type of spread alert.
type AlertType string

const (
	// AlertTypeIncrease represents an increase in spread.
	AlertTypeIncrease AlertType = "SPREAD_INCREASE"
	// AlertTypeDecrease represents a decrease in spread.
	AlertTypeDecrease AlertType = "SPREAD_DECREASE"
	// AlertTypeClosed represents a spread closing.
	AlertTypeClosed AlertType = "SPREAD_CLOSED"
	// AlertTypeOpened represents a spread opening.
	AlertTypeOpened AlertType = "SPREAD_OPENED"
)

// SpreadDetector monitors spread changes and generates alerts.
type SpreadDetector struct {
	config     *SpreadAlertConfig
	history    map[string]*SpreadHistory // key: instrument name
	logger     zerolog.Logger
	wasOpen    map[string]bool                          // tracks if spread was open in previous check
	lastAlerts map[string]map[time.Duration]SpreadAlert // tracks last alert sent per instrument/interval
}

// NewSpreadDetector creates a new spread change detector.
func NewSpreadDetector(config *SpreadAlertConfig, logger zerolog.Logger) *SpreadDetector {
	return &SpreadDetector{
		config:     config,
		history:    make(map[string]*SpreadHistory),
		logger:     logger,
		wasOpen:    make(map[string]bool),
		lastAlerts: make(map[string]map[time.Duration]SpreadAlert),
	}
}

// RecordSpread records a new spread measurement.
func (d *SpreadDetector) RecordSpread(instrumentName string, spread SpreadData) {
	if _, exists := d.history[instrumentName]; !exists {
		d.history[instrumentName] = NewSpreadHistory(instrumentName)
	}

	entry := SpreadHistoryEntry{
		Timestamp:     spread.Timestamp,
		Spread:        spread.Spread,
		SpreadPercent: spread.SpreadPercent,
		MOEXPrice:     spread.MOEXPrice,
		BinancePrice:  spread.BinancePrice,
	}

	d.history[instrumentName].Add(entry)
}

// DetectChanges checks for significant spread changes and returns alerts.
// instrumentName is the unique history key (e.g. MOEXSymbol); currentSpread carries display fields.
func (d *SpreadDetector) DetectChanges(instrumentName string, currentSpread SpreadData) []SpreadAlert {
	var alerts []SpreadAlert

	hist, exists := d.history[instrumentName]
	if !exists {
		return alerts
	}

	displayName := currentSpread.Name + " " + currentSpread.MOEXSymbol

	// Check for open/close events
	if alert := d.checkSpreadOpenClose(instrumentName, displayName, currentSpread); alert != nil {
		alerts = append(alerts, *alert)
	}

	// Check for changes over configured time intervals
	for _, interval := range d.config.TimeIntervals {
		if !hist.HasHistory(interval) {
			continue // Not enough history yet
		}

		pastEntry := hist.GetEntryAt(interval)
		if pastEntry == nil {
			continue
		}

		change := math.Abs(currentSpread.SpreadPercent) - math.Abs(pastEntry.SpreadPercent)
		absChange := math.Abs(change)

		if absChange >= d.config.ChangeThresholdPercent {
			// Check if we should suppress this alert (cooldown)
			if d.shouldSuppressAlert(instrumentName, interval, absChange) {
				continue
			}

			alertType := AlertTypeIncrease
			if change < 0 {
				alertType = AlertTypeDecrease
			}

			message := fmt.Sprintf(
				"Spread %s by %.2f%% over %s (was %.2f%%, now %.2f%%)",
				getChangeVerb(change),
				absChange,
				formatDuration(interval),
				pastEntry.SpreadPercent,
				currentSpread.SpreadPercent,
			)

			alert := SpreadAlert{
				InstrumentName: displayName,
				Type:           alertType,
				Message:        message,
				CurrentSpread:  currentSpread.SpreadPercent,
				PreviousSpread: pastEntry.SpreadPercent,
				Change:         change,
				TimeInterval:   interval,
				Timestamp:      time.Now(),
			}

			alerts = append(alerts, alert)

			// Record this alert for cooldown tracking
			d.recordAlert(instrumentName, interval, alert)
		}
	}

	return alerts
}

// checkSpreadOpenClose checks if spread has opened or closed.
// instrumentName is the unique history key; displayName is shown in alerts.
func (d *SpreadDetector) checkSpreadOpenClose(instrumentName, displayName string, currentSpread SpreadData) *SpreadAlert {
	absSpread := math.Abs(currentSpread.SpreadPercent)
	isClosed := absSpread < d.config.SpreadCloseThresholdPercent
	wasOpen, hadPrevious := d.wasOpen[instrumentName]

	// Update state
	d.wasOpen[instrumentName] = !isClosed

	if !hadPrevious {
		return nil // First measurement, no alert
	}

	if wasOpen && isClosed {
		// Spread closed
		return &SpreadAlert{
			InstrumentName: displayName,
			Type:           AlertTypeClosed,
			Message:        fmt.Sprintf("Spread closed (now %.2f%%, threshold: %.2f%%)", absSpread, d.config.SpreadCloseThresholdPercent),
			CurrentSpread:  currentSpread.SpreadPercent,
			Timestamp:      time.Now(),
		}
	}

	if !wasOpen && !isClosed {
		// Spread opened
		return &SpreadAlert{
			InstrumentName: displayName,
			Type:           AlertTypeOpened,
			Message:        fmt.Sprintf("Spread opened (now %.2f%%)", absSpread),
			CurrentSpread:  currentSpread.SpreadPercent,
			Timestamp:      time.Now(),
		}
	}

	return nil
}

// LogAlerts logs the alerts to the console.
func (d *SpreadDetector) LogAlerts(alerts []SpreadAlert) {
	for _, alert := range alerts {
		switch alert.Type {
		case AlertTypeClosed:
			d.logger.Info().
				Str("instrument", alert.InstrumentName).
				Float64("spread", alert.CurrentSpread).
				Msg(fmt.Sprintf("🔒 %s", alert.Message))
		case AlertTypeOpened:
			d.logger.Info().
				Str("instrument", alert.InstrumentName).
				Float64("spread", alert.CurrentSpread).
				Msg(fmt.Sprintf("🔓 %s", alert.Message))
		case AlertTypeIncrease:
			d.logger.Warn().
				Str("instrument", alert.InstrumentName).
				Float64("change", alert.Change).
				Str("interval", formatDuration(alert.TimeInterval)).
				Msg(fmt.Sprintf("📈 %s", alert.Message))
		case AlertTypeDecrease:
			d.logger.Info().
				Str("instrument", alert.InstrumentName).
				Float64("change", alert.Change).
				Str("interval", formatDuration(alert.TimeInterval)).
				Msg(fmt.Sprintf("📉 %s", alert.Message))
		}
	}
}

// getChangeVerb returns a verb describing the change direction.
func getChangeVerb(change float64) string {
	if change > 0 {
		return "increased"
	}
	return "decreased"
}

// formatDuration formats a duration in a human-readable way.
func formatDuration(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// shouldSuppressAlert checks if we should suppress this alert due to cooldown.
func (d *SpreadDetector) shouldSuppressAlert(instrumentName string, interval time.Duration, currentChange float64) bool {
	instrumentAlerts, exists := d.lastAlerts[instrumentName]
	if !exists {
		return false // No previous alerts, don't suppress
	}

	lastAlert, exists := instrumentAlerts[interval]
	if !exists {
		return false // No previous alert for this interval, don't suppress
	}

	// Calculate time since last alert
	timeSinceLastAlert := time.Since(lastAlert.Timestamp)

	// Suppress if:
	// 1. Less than the interval period has passed since last alert
	// 2. AND the change hasn't grown significantly (by another threshold amount)
	if timeSinceLastAlert < interval {
		lastChange := math.Abs(lastAlert.Change)
		changeDelta := math.Abs(currentChange - lastChange)

		// Only send new alert if change increased by at least threshold amount
		if changeDelta < d.config.ChangeThresholdPercent {
			return true // Suppress
		}
	}

	return false // Don't suppress
}

// recordAlert records an alert for cooldown tracking.
func (d *SpreadDetector) recordAlert(instrumentName string, interval time.Duration, alert SpreadAlert) {
	if _, exists := d.lastAlerts[instrumentName]; !exists {
		d.lastAlerts[instrumentName] = make(map[time.Duration]SpreadAlert)
	}
	d.lastAlerts[instrumentName][interval] = alert
}
