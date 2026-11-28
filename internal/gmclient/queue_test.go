package gmclient

import "testing"

func TestQueueReportsBacklogOnceAndDropsNothing(t *testing.T) {
	reports := 0
	q := newEventQueue(func(int) { reports++ })
	for i := range queueHighWater + 10 {
		q.push(1, i)
	}
	if reports != 1 {
		t.Fatalf("backlog reported %d times, want once", reports)
	}
	if got := len(q.drain()); got != queueHighWater+10 {
		t.Fatalf("drained %d events, want all %d", got, queueHighWater+10)
	}
	for i := range queueHighWater {
		q.push(1, i)
	}
	if reports != 2 {
		t.Fatal("a new crossing after a drain must be reported again")
	}
}
