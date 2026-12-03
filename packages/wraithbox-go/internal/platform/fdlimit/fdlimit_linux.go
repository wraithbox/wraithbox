package fdlimit

// ceiling is the most descriptors the process can be given: on Linux the
// hard limit.
func ceiling(hard uint64) (uint64, error) { return hard, nil }
