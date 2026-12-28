package socket

// ownedByOther is always false, since the temp directory is per-user.
func ownedByOther(string) bool { return false }
