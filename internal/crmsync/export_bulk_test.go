package crmsync

// SetBulkCheck lets a test lower how many lookups are read both ways, and gives back what it was.
func SetBulkCheck(n int) (old int) { old, bulkCheck = bulkCheck, n; return old }
