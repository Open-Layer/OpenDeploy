//go:build race

package compose

import "time"

// patience is the same as without the race detector, which makes this code about
// fifteen times slower.
const patience = 30 * time.Second
