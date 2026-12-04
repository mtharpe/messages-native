//go:build bench_fixture

package main

import (
	"fmt"
	"testing"
	"time"
)

func TestFullSyntheticSeedOpensTenCachedThreads(t *testing.T) {
	dir := privateSeedDir(t)
	if err := seed(dir, 200, 2000, false); err != nil {
		t.Fatal(err)
	}
	ctrl, err := startSyntheticController(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	for index := 0; index < benchmarkThreadCount; index++ {
		id := fmt.Sprintf("bench-conv-%03d", index)
		ctrl.OpenConversation(id)
		deadline := time.Now().Add(10 * time.Second)
		for len(ctrl.Thread(id).Messages) == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if n := len(ctrl.Thread(id).Messages); n == 0 {
			t.Fatalf("synthetic thread ordinal %d has no cached page", index)
		}
	}
}
