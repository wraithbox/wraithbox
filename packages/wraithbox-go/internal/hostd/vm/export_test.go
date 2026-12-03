package vm

// SetGeneration sets slot's recorded generation, so a test can reach
// the generation checks of Stop and ConnectGuest with 0, which Start
// never hands out.
func SetGeneration(m *Manager, slot Slot, g uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.slots[slot].generation = g
}

// Locked reports whether m's lock is held, for a test's audit writer
// that checks a record is accepted inside the manager's critical
// section.
func Locked(m *Manager) bool {
	if m.mu.TryLock() {
		m.mu.Unlock()
		return false
	}
	return true
}
