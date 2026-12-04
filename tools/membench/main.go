// Command membench is the QA benchmark harness for ticket #16. It never ships.
//
// It has two modes, both on a throwaway directory and a fixed, benchmark-only
// cache key (not a secret: the data is synthetic and the directory is removed):
//
//	membench seed -dir D [-photos]  fill D with a full encrypted cache (-photos: one photo each)
//	membench run  -dir D            start the real UI and Controller over D
//
// "run" is the real app wiring (app.Controller, ui.RunWith) over the fake
// Messenger, started already paired and bound to the fake phone, so it paints
// from the cache exactly like a warm start. It measures nothing itself: the
// driver script samples /proc/<pid>/smaps_rollup and sends X11 input.
package main

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"fyne.io/fyne/v2"

	"messages-native/internal/cache"
	"messages-native/internal/config"
	"messages-native/internal/domain"
	"messages-native/internal/fake"
	"messages-native/internal/memtrim"
	"messages-native/internal/session"
	"messages-native/internal/ui"
)

// benchKey is the fixed cache key of this harness. Synthetic data only.
var benchKey = slices.Repeat([]byte{0x42}, session.CacheKeySize)

// benchSession is the blob that makes the Controller start paired.
var benchSession = domain.SessionData("membench-session")

// messageStepMinutes spaces the synthetic messages of a conversation.
const messageStepMinutes = 3

// markerName is written by seed and required by run: the fixed key must never
// be pointed at a real cache (a mismatch would make the Controller wipe it).
const markerName = ".membench"

// seedBatch is how many messages go into one cache write.
const seedBatch = 500

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	dir := fs.String("dir", "", "cache directory (required)")
	convs := fs.Int("convs", config.CacheMaxConversations, "seed: conversations")
	perConv := fs.Int("messages", config.CacheMaxMessagesPerConversation, "seed: messages per conversation")
	threads := fs.Int("threads", 0, "run: open this many threads by themselves, scrolling each (0: no scenario, drive it with input)")
	scrolls := fs.Int("scrolls", 4, "run: scrolls to the top per thread (with -threads)")
	photos := fs.Bool("photos", false, "seed: also store one synthetic contact photo per conversation (#21)")
	driver := fs.String("driver", "mouse", "run: explicit mouse or programmatic viewport driver")
	_ = fs.Parse(os.Args[2:])
	if *dir == "" {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "seed":
		err = seed(*dir, *convs, *perConv, *photos)
	case "run":
		err = run(*dir, *threads, *scrolls, *driver)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "membench:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: membench seed|run -dir DIR [-convs N] [-messages N] [-threads N] [-scrolls N]")
	os.Exit(2)
}

func seed(dir string, convs, perConv int, photos bool) error {
	if convs < 1 || convs > config.CacheMaxConversations || perConv < 1 || perConv > config.CacheMaxMessagesPerConversation {
		return fmt.Errorf("invalid synthetic seed dimensions")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return fmt.Errorf("synthetic seed requires a private real directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		return fmt.Errorf("synthetic seed requires an empty directory")
	}
	store, err := cache.Open(dir, benchKey)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	if err := store.BindPhone(fake.PhoneID); err != nil { // else the app wipes the cache
		return err
	}
	now := time.Now().Add(-time.Hour) // older than the fake Messenger's own seed
	var all []domain.Conversation
	for c := 0; c < convs; c++ {
		all = append(all, conversation(c, now))
	}
	if err := store.UpsertConversations(all); err != nil {
		return err
	}
	for c := 0; c < convs; c++ {
		id := all[c].ID
		for from := 0; from < perConv; from += seedBatch {
			to := min(from+seedBatch, perConv)
			batch := make([]domain.Message, 0, to-from)
			for m := from; m < to; m++ {
				batch = append(batch, message(id, c, m, now))
			}
			if err := store.UpsertMessages(id, batch); err != nil {
				return err
			}
		}
	}
	if photos {
		if err := seedPhotos(store, convs, now); err != nil {
			return err
		}
	}
	if err := store.Maintain(); err != nil { // apply the caps like the real app does after first paint
		return err
	}
	if err := store.Close(); err != nil {
		return err
	}
	return writeSeedManifest(dir, seedManifest{Conversations: convs, MessagesPerConversation: perConv})
}

func conversation(c int, now time.Time) domain.Conversation {
	return domain.Conversation{
		ID:           fmt.Sprintf("bench-conv-%03d", c),
		Name:         fmt.Sprintf("Bench Contact %03d", c),
		Participants: []domain.Participant{{ID: participantID(c), Name: fmt.Sprintf("Bench Contact %03d", c)}},
		LastActivity: now.Add(-time.Duration(c) * time.Minute),
		Preview:      "Synthetic preview text for the conversation list",
	}
}

func message(convID string, c, m int, now time.Time) domain.Message {
	fromMe := m%3 == 0
	return domain.Message{
		ID:         fmt.Sprintf("%s-m%05d", convID, m),
		ConvID:     convID,
		SenderID:   participantID(c),
		SenderName: fmt.Sprintf("Bench Contact %03d", c),
		Text:       fmt.Sprintf("Synthetic message %d of %s: the quick brown fox jumps over the lazy dog.", m, convID),
		Timestamp:  now.Add(-time.Duration(m) * messageStepMinutes * time.Minute).Add(-time.Duration(c) * time.Second),
		FromMe:     fromMe,
		Status:     domain.StatusDelivered,
	}
}

func run(dir string, threads, scrolls int, driver string) error {
	if driver != "mouse" && driver != "programmatic" {
		return fmt.Errorf("unknown synthetic benchmark driver")
	}
	if driver == "programmatic" && (threads != 0 || os.Getenv("MEMBENCH_PROOF_FILE") == "" || os.Getenv("MEMBENCH_PROOF_CONTROL") == "") {
		return fmt.Errorf("programmatic driver requires private viewport proof and no legacy scenario")
	}
	if _, err := readSeedManifest(dir); err != nil {
		return fmt.Errorf("%s is not a completed membench seed: %w", dir, err)
	}
	memtrim.Apply() // same memory settings as the app's main
	ctrl, err := startSyntheticController(dir)
	if err != nil {
		return err
	}
	defer func() { _ = ctrl.Close() }()
	var opts []ui.Option
	if path := os.Getenv("MEMBENCH_CLICK_DEBUG"); path != "" {
		opts = append(opts, benchmarkFirstRowGeometry(path))
	}
	if path := os.Getenv("MEMBENCH_PROOF_FILE"); path != "" {
		manifest, err := readSeedManifest(dir)
		if err != nil {
			return err
		}
		method := mouseMethodVersion
		if driver == "programmatic" {
			method = programmaticMethodVersion
		}
		proof, err := newWorkloadRuntimeForMethod(manifest, path, os.Getenv("MEMBENCH_PROOF_CONTROL"), method)
		if err != nil {
			return err
		}
		opts = append(opts, ui.WithBenchmarkViewportObserver(proof.NeedsFrame, proof.Observe))
		if driver == "programmatic" {
			controlPath := os.Getenv("MEMBENCH_PROOF_CONTROL")
			opts = append(opts, ui.WithBenchmarkProgrammaticActions(func(actions *ui.BenchmarkProgrammaticActions) {
				if err := runProgrammaticViewport(path, controlPath, actions); err != nil {
					fmt.Fprintln(os.Stderr, "membench: programmatic driver:", err)
					fyne.Do(func() { fyne.CurrentApp().Quit() })
				}
			}))
		}
	}
	if threads > 0 { // hands-free: prints "scenario: done" on stderr when finished
		opts = append(opts, ui.WithScenario(ui.Scenario{Threads: threads, ScrollsPerThread: scrolls}))
	}
	ui.RunWith(ctrl, opts...)
	return nil
}

type staticSecret struct {
	mu   sync.Mutex
	blob domain.SessionData
}

func (s *staticSecret) Load() (domain.SessionData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blob == nil {
		return nil, session.ErrNotFound
	}
	return slices.Clone(s.blob), nil
}

func (s *staticSecret) Save(b domain.SessionData) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blob = slices.Clone(b)
	return nil
}

func (s *staticSecret) Delete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blob = nil
	return nil
}

type staticKey struct{}

func (staticKey) Load() (session.CacheKey, error)         { return slices.Clone(benchKey), nil }
func (staticKey) LoadOrCreate() (session.CacheKey, error) { return slices.Clone(benchKey), nil }
func (staticKey) Delete() error                           { return nil }
