package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"messages-native/internal/ui"
)

func privateProofFiles(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	proof, control := filepath.Join(dir, "run1-proof.txt"), filepath.Join(dir, "run1-control.txt")
	for _, path := range []string{proof, control} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return proof, control
}

func observeProofFrame(r *workloadRuntime, frame benchmarkFrame) bool {
	return r.Observe(ui.BenchmarkViewportFrame{ConversationID: frame.ConversationID,
		VisibleMessageIDs: frame.VisibleMessageIDs, WindowOldestID: frame.WindowOldestID,
		WindowNewestID: frame.WindowNewestID, WindowMessageCount: frame.WindowMessageCount,
		WindowMessageIDs: frame.WindowMessageIDs,
		ListReady:        true})
}

func writeProofControl(t *testing.T, path, command string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(command+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWorkloadRuntimeWritesPrivateCountOnlyProof(t *testing.T) {
	proofPath, controlPath := privateProofFiles(t)
	r, err := newWorkloadRuntime(seedManifest{Conversations: 200, MessagesPerConversation: 2000}, proofPath, controlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Observe(ui.BenchmarkViewportFrame{ListReady: true}) {
		t.Fatal("observer stopped before list frame")
	}
	for index := 0; index < benchmarkThreadCount; index++ {
		writeProofControl(t, controlPath, "open="+strconv.Itoa(index))
		if !observeProofFrame(r, proofFrame(index, 0, 1, 49, 0)) {
			t.Fatalf("observer stopped at open %d", index)
		}
	}
	writeProofControl(t, controlPath, "older")
	if !observeProofFrame(r, proofFrame(9, 0, 1, 49, 0)) {
		t.Fatal("observer stopped before older phase")
	}
	pulse := 0
	for ordinal := 10; ordinal < 1010; ordinal += 10 {
		pulse++
		writeProofControl(t, controlPath, "pulse="+strconv.Itoa(pulse))
		oldest, newest := olderPageWindow(ordinal, 10)
		if !observeProofFrame(r, proofFrame(9, ordinal, 10, oldest, newest)) {
			t.Fatalf("observer stopped during older phase at %d", ordinal)
		}
	}
	writeProofControl(t, controlPath, "newer")
	oldest, newest := olderPageWindow(1000, 10)
	if !observeProofFrame(r, proofFrame(9, 1000, 1, oldest, newest)) {
		t.Fatal("observer stopped before newer phase")
	}
	for ordinal := 990; ordinal >= 0; ordinal -= 10 {
		pulse++
		writeProofControl(t, controlPath, "pulse="+strconv.Itoa(pulse))
		oldest, newest := newerPageWindow(ordinal)
		if !observeProofFrame(r, proofFrame(9, ordinal, 10, oldest, newest)) {
			t.Fatalf("observer stopped during newer phase at %d", ordinal)
		}
	}
	writeProofControl(t, controlPath, "finish")
	if observeProofFrame(r, proofFrame(9, 0, 1, 49, 0)) {
		t.Fatal("observer kept capturing frames after completed proof")
	}
	data, err := os.ReadFile(proofPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, expected := range []string{"proof_status=passed", "list_frame=1", "open_count=10", "older_ready=1", "newer_ready=1"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing proof field %q", expected)
		}
	}
	if strings.Contains(text, "bench-conv") || strings.Contains(text, "Synthetic message") {
		t.Fatal("private proof wrote an ID or message text")
	}
	if info, err := os.Stat(proofPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("proof file mode = %v, err %v", info, err)
	}
}

func TestWorkloadRuntimeCapturesOnlyPendingCommands(t *testing.T) {
	proofPath, controlPath := privateProofFiles(t)
	r, err := newWorkloadRuntime(seedManifest{Conversations: 200, MessagesPerConversation: 2000}, proofPath, controlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !r.NeedsFrame() {
		t.Fatal("initial list frame was not requested")
	}
	r.Observe(ui.BenchmarkViewportFrame{ListReady: true})
	if r.NeedsFrame() {
		t.Fatal("idle observer still requested full-canvas captures")
	}
	writeProofControl(t, controlPath, "open=0")
	if !r.NeedsFrame() {
		t.Fatal("thread command did not request a capture")
	}
	r.Observe(ui.BenchmarkViewportFrame{ListReady: true})
	if !r.NeedsFrame() {
		t.Fatal("loading placeholder stopped captures before thread painted")
	}
	observeProofFrame(r, proofFrame(0, 0, 1, 49, 0))
	if r.NeedsFrame() {
		t.Fatal("completed thread kept capturing without input")
	}
}

func TestWorkloadRuntimeRejectsWrongControlAndNonPrivateFile(t *testing.T) {
	proofPath, controlPath := privateProofFiles(t)
	if err := os.Chmod(proofPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newWorkloadRuntime(seedManifest{Conversations: 200, MessagesPerConversation: 2000}, proofPath, controlPath); err == nil {
		t.Fatal("accepted world-readable proof file")
	}
	if err := os.Chmod(proofPath, 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := newWorkloadRuntime(seedManifest{Conversations: 200, MessagesPerConversation: 2000}, proofPath, controlPath)
	if err != nil {
		t.Fatal(err)
	}
	writeProofControl(t, controlPath, "open=1")
	if r.Observe(ui.BenchmarkViewportFrame{ListReady: true}) {
		t.Fatal("wrong first control did not stop observer")
	}
	data, err := os.ReadFile(proofPath)
	if err != nil || !strings.Contains(string(data), "proof_status=failed") {
		t.Fatalf("failed control was not recorded privately: %q %v", data, err)
	}
}

func TestWorkloadRuntimeProgrammaticMethodIsExplicit(t *testing.T) {
	proofPath, controlPath := privateProofFiles(t)
	manifest := seedManifest{Conversations: 200, MessagesPerConversation: 2000}
	if _, err := newWorkloadRuntimeForMethod(manifest, proofPath, controlPath, "automatic"); err == nil {
		t.Fatal("accepted an unknown or automatic driver")
	}
	r, err := newWorkloadRuntimeForMethod(manifest, proofPath, controlPath, programmaticMethodVersion)
	if err != nil {
		t.Fatal(err)
	}
	r.Observe(ui.BenchmarkViewportFrame{ListReady: true})
	writeProofControl(t, controlPath, "start")
	if !r.Observe(ui.BenchmarkViewportFrame{ListReady: true}) {
		t.Fatal("programmatic start command failed")
	}
	data, err := os.ReadFile(proofPath)
	if err != nil || !strings.Contains(string(data), "method_version="+programmaticMethodVersion) {
		t.Fatalf("programmatic proof label missing: %q %v", data, err)
	}
}
