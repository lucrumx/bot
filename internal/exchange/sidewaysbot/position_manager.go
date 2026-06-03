package sidewaysbot

import "sync"

// PositionManager is a thread-safe in-memory store of active sideways positions.
type PositionManager struct {
	mu       sync.Mutex
	open     map[string]*ActivePosition
	maxCount int
}

// NewPositionManager creates a manager that allows at most maxCount concurrent positions.
func NewPositionManager(maxCount int) *PositionManager {
	return &PositionManager{open: make(map[string]*ActivePosition), maxCount: maxCount}
}

// Add registers a position. Returns false if max is reached or symbol already open.
func (m *PositionManager) Add(pos *ActivePosition) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.open) >= m.maxCount {
		return false
	}
	if _, exists := m.open[pos.Symbol]; exists {
		return false
	}
	m.open[pos.Symbol] = pos
	return true
}

// Remove deletes the position for symbol.
func (m *PositionManager) Remove(symbol string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.open, symbol)
}

// Find returns the position for symbol, or (nil, false).
func (m *PositionManager) Find(symbol string) (*ActivePosition, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.open[symbol]
	return p, ok
}

// Full returns true when no more positions can be added.
func (m *PositionManager) Full() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.open) >= m.maxCount
}

// Count returns the current number of open positions.
func (m *PositionManager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.open)
}

// All returns a snapshot of all open positions (safe to iterate after the call).
func (m *PositionManager) All() []*ActivePosition {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]*ActivePosition, 0, len(m.open))
	for _, p := range m.open {
		result = append(result, p)
	}
	return result
}
