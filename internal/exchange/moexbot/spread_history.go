package moexbot

import (
	"sync"
	"time"
)

// SpreadHistoryEntry represents a single historical spread measurement.
type SpreadHistoryEntry struct {
	Timestamp     time.Time
	Spread        float64
	SpreadPercent float64
	MOEXPrice     float64
	BinancePrice  float64
}

// SpreadHistory stores historical spread data for a single instrument.
type SpreadHistory struct {
	InstrumentName string
	Entries        []SpreadHistoryEntry
	mu             sync.RWMutex
}

// NewSpreadHistory creates a new spread history tracker.
func NewSpreadHistory(instrumentName string) *SpreadHistory {
	return &SpreadHistory{
		InstrumentName: instrumentName,
		Entries:        make([]SpreadHistoryEntry, 0, 1000), // Pre-allocate for ~8 hours at 30s interval
	}
}

// Add adds a new spread entry to the history.
func (h *SpreadHistory) Add(entry SpreadHistoryEntry) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.Entries = append(h.Entries, entry)

	// Keep only last 24 hours of data (at 30s interval = 2880 entries)
	if len(h.Entries) > 2880 {
		h.Entries = h.Entries[len(h.Entries)-2880:]
	}
}

// GetEntryAt returns the spread entry closest to the specified time in the past.
// Returns nil if no entry exists within reasonable distance.
func (h *SpreadHistory) GetEntryAt(duration time.Duration) *SpreadHistoryEntry {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if len(h.Entries) == 0 {
		return nil
	}

	targetTime := time.Now().Add(-duration)

	// Find the entry closest to targetTime
	var closest *SpreadHistoryEntry
	minDiff := time.Duration(1<<63 - 1) // Max duration

	for i := len(h.Entries) - 1; i >= 0; i-- {
		entry := &h.Entries[i]
		diff := entry.Timestamp.Sub(targetTime)
		if diff < 0 {
			diff = -diff
		}

		if diff < minDiff {
			minDiff = diff
			closest = entry
		}

		// If we're going too far back, stop
		if entry.Timestamp.Before(targetTime.Add(-5 * time.Minute)) {
			break
		}
	}

	// Only return if we found an entry within 2 minutes of target time
	if minDiff < 2*time.Minute {
		return closest
	}

	return nil
}

// GetLatest returns the most recent spread entry.
func (h *SpreadHistory) GetLatest() *SpreadHistoryEntry {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if len(h.Entries) == 0 {
		return nil
	}

	return &h.Entries[len(h.Entries)-1]
}

// HasHistory returns true if there's enough history to make comparisons.
func (h *SpreadHistory) HasHistory(duration time.Duration) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if len(h.Entries) < 2 {
		return false
	}

	oldestNeeded := time.Now().Add(-duration)
	return h.Entries[0].Timestamp.Before(oldestNeeded.Add(2 * time.Minute))
}
