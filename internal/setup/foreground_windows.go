package setup

// inForeground is always true: Windows does not stop a background program that reads.
func inForeground(int) bool { return true }
