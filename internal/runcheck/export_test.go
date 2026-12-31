package runcheck

// SetPage sets how many runs c reads at once.
func SetPage(c *Checker, n int) { c.page = n }
