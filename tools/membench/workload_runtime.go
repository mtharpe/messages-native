package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"messages-native/internal/ui"
)

const (
	mouseMethodVersion        = "mouse-viewport-v2"
	programmaticMethodVersion = "programmatic-viewport-v1"
)

// workloadRuntime reads only private synthetic phase commands and writes only
// ordinals/counts. It never records names, text or full conversation IDs.
type workloadRuntime struct {
	proof           *workloadProof
	methodVersion   string
	proofPath       string
	controlPath     string
	lastCommand     string
	lastRecord      string
	listReady       bool
	frameConv       int
	frameWindow     int
	frameVisible    int
	frameVisibleMin int
	frameVisibleMax int
	frameBound      int
	frameCanvas     int
	frameViewport   int
	frameOldest     int
	frameNewest     int
	acceptedOldest  int
	acceptedNewest  int
	waitingFrame    bool
	nextPulse       int
	pulseBefore     int
	status          string
	reason          string
}

func newWorkloadRuntime(manifest seedManifest, proofPath, controlPath string) (*workloadRuntime, error) {
	return newWorkloadRuntimeForMethod(manifest, proofPath, controlPath, mouseMethodVersion)
}

func newWorkloadRuntimeForMethod(manifest seedManifest, proofPath, controlPath, method string) (*workloadRuntime, error) {
	if method != mouseMethodVersion && method != programmaticMethodVersion {
		return nil, errWorkloadProof
	}
	p, err := newWorkloadProof(manifest)
	if err != nil {
		return nil, err
	}
	run, ok := proofRunNumber(proofPath)
	if !ok || filepath.Base(controlPath) != fmt.Sprintf("run%d-control.txt", run) ||
		filepath.Dir(proofPath) != filepath.Dir(controlPath) ||
		!privateRegularFile(proofPath) || !privateRegularFile(controlPath) {
		return nil, errWorkloadProof
	}
	r := &workloadRuntime{proof: p, methodVersion: method, proofPath: proofPath, controlPath: controlPath, status: "waiting", nextPulse: 1,
		frameConv: -1, frameOldest: -1, frameNewest: -1, frameVisibleMin: -1, frameVisibleMax: -1}
	if err := r.writeRecord(); err != nil {
		return nil, err
	}
	return r, nil
}

// NeedsFrame polls a 32-byte private control file without touching the UI.
// Canvas capture runs only for the initial list, an outstanding open/pulse,
// or a changed phase command, rather than on every timer tick.
func (r *workloadRuntime) NeedsFrame() bool {
	if r.status == "passed" || r.status == "failed" {
		return false
	}
	command, err := os.ReadFile(r.controlPath)
	if err != nil || len(command) > 32 {
		return true // Observe will fail closed and record the reason
	}
	return !r.listReady || r.waitingFrame || strings.TrimSpace(string(command)) != r.lastCommand
}

func proofRunNumber(path string) (int, bool) {
	name := filepath.Base(path)
	if !strings.HasPrefix(name, "run") || !strings.HasSuffix(name, "-proof.txt") {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "run"), "-proof.txt"))
	return n, err == nil && n >= 1 && n <= 3
}

func privateRegularFile(path string) bool {
	file, err := os.Lstat(path)
	if err != nil || !file.Mode().IsRegular() || file.Mode().Perm() != 0o600 {
		return false
	}
	dir, err := os.Lstat(filepath.Dir(path))
	return err == nil && dir.IsDir() && dir.Mode().Perm() == 0o700
}

// Observe runs outside the Fyne UI thread. false stops the frame sampler so
// it cannot disturb the later idle-PSS period.
func (r *workloadRuntime) Observe(frame ui.BenchmarkViewportFrame) bool {
	if r.status == "passed" || r.status == "failed" {
		return false
	}
	if frame.ListReady {
		r.listReady = true
	}
	r.frameConv = -1
	if strings.HasPrefix(frame.ConversationID, "bench-conv-") && len(frame.ConversationID) == len("bench-conv-000") {
		if index, err := strconv.Atoi(strings.TrimPrefix(frame.ConversationID, "bench-conv-")); err == nil &&
			fmt.Sprintf("bench-conv-%03d", index) == frame.ConversationID && index < 200 {
			r.frameConv = index
		}
	}
	r.frameWindow = frame.WindowMessageCount
	r.frameVisible = len(frame.VisibleMessageIDs)
	r.frameVisibleMin, r.frameVisibleMax = -1, -1
	for _, id := range frame.VisibleMessageIDs {
		ordinal, err := parseSyntheticOrdinal(frame.ConversationID, id)
		if err != nil {
			continue // proof.Observe rejects malformed IDs below
		}
		if r.frameVisibleMin < 0 || ordinal < r.frameVisibleMin {
			r.frameVisibleMin = ordinal
		}
		if ordinal > r.frameVisibleMax {
			r.frameVisibleMax = ordinal
		}
	}
	r.frameBound, r.frameCanvas, r.frameViewport = frame.BoundRows, frame.CanvasRows, frame.ViewportHeight
	r.frameOldest, r.frameNewest = -1, -1
	if frame.ConversationID != "" {
		if ordinal, err := parseSyntheticOrdinal(frame.ConversationID, frame.WindowOldestID); err == nil {
			r.frameOldest = ordinal
		}
		if ordinal, err := parseSyntheticOrdinal(frame.ConversationID, frame.WindowNewestID); err == nil {
			r.frameNewest = ordinal
		}
	}
	r.acceptedOldest, r.acceptedNewest = r.proof.previousWindowOldest, r.proof.previousWindowNewest
	command, err := os.ReadFile(r.controlPath)
	if err != nil || len(command) > 32 {
		r.fail("control_unreadable")
		return false
	}
	cmd := strings.TrimSpace(string(command))
	if cmd != r.lastCommand {
		if !r.applyCommand(cmd) {
			r.fail("control_invalid")
			return false
		}
		r.lastCommand = cmd
	}
	if r.status != "passed" {
		if err := r.proof.Observe(benchmarkFrame{ConversationID: frame.ConversationID,
			VisibleMessageIDs: frame.VisibleMessageIDs, WindowOldestID: frame.WindowOldestID,
			WindowNewestID: frame.WindowNewestID, WindowMessageCount: frame.WindowMessageCount,
			WindowMessageIDs: frame.WindowMessageIDs,
			Completed:        true}); err != nil {
			r.fail("frame_invalid")
			return false
		}
	}
	if strings.HasPrefix(cmd, "open=") {
		index, _ := strconv.Atoi(strings.TrimPrefix(cmd, "open="))
		r.waitingFrame = r.proof.OpenCount() <= index
	} else if strings.HasPrefix(cmd, "pulse=") {
		count := r.proof.OlderCount()
		if r.proof.phase == proofNewer {
			count = r.proof.NewerCount()
		}
		r.waitingFrame = count <= r.pulseBefore
	}
	if err := r.writeRecord(); err != nil {
		return false
	}
	return r.status != "passed"
}

func (r *workloadRuntime) applyCommand(cmd string) bool {
	if cmd == "" {
		return true
	}
	if cmd == "start" {
		return r.methodVersion == programmaticMethodVersion && r.listReady && r.proof.phase == proofOpening
	}
	if strings.HasPrefix(cmd, "open=") {
		if !r.listReady {
			return false
		}
		index, err := strconv.Atoi(strings.TrimPrefix(cmd, "open="))
		if err != nil || r.proof.ExpectOpen(index) != nil {
			return false
		}
		r.waitingFrame = true
		return true
	}
	if strings.HasPrefix(cmd, "pulse=") {
		index, err := strconv.Atoi(strings.TrimPrefix(cmd, "pulse="))
		if err != nil || index != r.nextPulse || (r.proof.phase != proofOlder && r.proof.phase != proofNewer) {
			return false
		}
		r.nextPulse++
		r.pulseBefore = r.proof.OlderCount()
		if r.proof.phase == proofNewer {
			r.pulseBefore = r.proof.NewerCount()
		}
		r.waitingFrame = true
		return true
	}
	switch cmd {
	case "older":
		return r.proof.BeginOlder() == nil
	case "newer":
		return r.proof.BeginNewer() == nil
	case "finish":
		if r.proof.Finish() != nil {
			return false
		}
		r.status = "passed"
		return true
	default:
		return false
	}
}

func (r *workloadRuntime) fail(reason string) {
	r.status, r.reason = "failed", reason
	_ = r.writeRecord()
}

func (r *workloadRuntime) record() string {
	p := r.proof
	list := 0
	if r.listReady {
		list = 1
	}
	olderPaged, newerPaged, olderReady, newerReady := 0, 0, 0, 0
	if p.OlderPaged() {
		olderPaged = 1
	}
	if p.NewerPaged() {
		newerPaged = 1
	}
	if p.OlderReady() {
		olderReady = 1
	}
	if p.NewerReady() {
		newerReady = 1
	}
	var b strings.Builder
	fmt.Fprintf(&b, "proof_status=%s\nphase=%s\nmethod_version=%s\nseed_conversations=200\nseed_messages_per_conversation=2000\nlist_frame=%d\nopen_count=%d\n",
		r.status, p.Phase(), r.methodVersion, list, p.OpenCount())
	fmt.Fprintf(&b, "frame_conversation_ordinal=%d\nframe_window_count=%d\nframe_visible_count=%d\nframe_bound_rows=%d\nframe_canvas_rows=%d\nframe_viewport_height=%d\n",
		r.frameConv, r.frameWindow, r.frameVisible, r.frameBound, r.frameCanvas, r.frameViewport)
	fmt.Fprintf(&b, "frame_oldest_ordinal=%d\nframe_newest_ordinal=%d\naccepted_oldest_ordinal=%d\naccepted_newest_ordinal=%d\n",
		r.frameOldest, r.frameNewest, r.acceptedOldest, r.acceptedNewest)
	fmt.Fprintf(&b, "frame_visible_min_ordinal=%d\nframe_visible_max_ordinal=%d\n", r.frameVisibleMin, r.frameVisibleMax)
	fmt.Fprintf(&b, "pulse_index=%d\n", r.nextPulse-1)
	for i := 0; i < p.OpenCount(); i++ {
		fmt.Fprintf(&b, "selection_index_%d=%d\nopen_ordinal_%d=%d\n", i, i, i, p.openOrdinals[i])
	}
	fmt.Fprintf(&b, "older_unique=%d\nolder_endpoint=%d\nolder_paged=%d\nolder_ready=%d\nnewer_unique=%d\nnewer_endpoint=%d\nnewer_paged=%d\nnewer_ready=%d\n",
		p.OlderCount(), p.olderEndpoint, olderPaged, olderReady,
		p.NewerCount(), p.newerEndpoint, newerPaged, newerReady)
	if r.reason != "" {
		fmt.Fprintf(&b, "failure_reason=%s\n", r.reason)
	}
	return b.String()
}

func (r *workloadRuntime) writeRecord() error {
	text := r.record()
	if text == r.lastRecord {
		return nil
	}
	if !privateRegularFile(r.proofPath) {
		return errWorkloadProof
	}
	tmp, err := os.CreateTemp(filepath.Dir(r.proofPath), ".proof-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(text); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), r.proofPath); err != nil {
		return err
	}
	r.lastRecord = text
	return nil
}
