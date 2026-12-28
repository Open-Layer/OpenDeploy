package compose

import (
	"sync"
	"testing"
)

func TestMemo(t *testing.T) {
	var memo Memo[int]
	count := 0
	read := func() int { count++; return count }
	get := func(name, text string, want int) {
		t.Helper()
		if got := memo.Get(name, text, read); got != want {
			t.Errorf("%s with %q is %d, want %d", name, text, got, want)
		}
	}
	get("a", "one", 1)
	get("a", "one", 1)
	get("b", "one", 2)
	get("a", "two", 3)
	get("b", "one", 2)
	get("a", "one", 4)
	memo.Forget("a")
	get("a", "one", 5)
	if len(memo.known) != 2 {
		t.Errorf("it remembers %d things", len(memo.known))
	}

	// Everybody who asks at once waits for one reading.
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() { memo.Get("c", "one", read) })
	}
	group.Wait()
	if count != 6 {
		t.Errorf("it read %d times", count)
	}
}
