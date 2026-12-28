//go:build !race

package compose

import "time"

// patience is how long a person waits for a file.
const patience = 2 * time.Second
