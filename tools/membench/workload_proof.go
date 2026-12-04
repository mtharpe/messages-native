package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"messages-native/internal/config"
)

const (
	benchmarkThreadCount  = 10
	benchmarkScrollProof  = 1000
	newestOrdinalRange    = 10
	syntheticMessageCount = config.CacheMaxMessagesPerConversation
)

var errWorkloadProof = errors.New("synthetic benchmark workload proof failed")

// benchmarkFrame contains IDs only in memory. The observer must supply it
// after a completed canvas frame and only for viewport-intersecting rows.
type benchmarkFrame struct {
	ConversationID     string
	VisibleMessageIDs  []string
	WindowOldestID     string
	WindowNewestID     string
	WindowMessageCount int
	WindowMessageIDs   []string
	Completed          bool
}

type proofPhase int

const (
	proofOpening proofPhase = iota
	proofAwaitOlder
	proofOlder
	proofNewer
	proofComplete
)

// workloadProof accepts observed UI frames, never input event counts.
type workloadProof struct {
	phase                proofPhase
	expecting            bool
	openCount            int
	openOrdinals         [benchmarkThreadCount]int
	startOrdinal         int
	startWindowOldest    int
	startWindowNewest    int
	previousWindowOldest int
	previousWindowNewest int
	olderSeen            map[int]bool
	newerSeen            map[int]bool
	olderEndpoint        int
	newerEndpoint        int
	olderPaged           bool
	newerPaged           bool
	olderPageStepSeen    bool
	newerPageStepSeen    bool
	olderEndWindowNewest int
	olderEndWindowOldest int
}

func newWorkloadProof(seed seedManifest) (*workloadProof, error) {
	if seed.Conversations != config.CacheMaxConversations || seed.MessagesPerConversation != syntheticMessageCount {
		return nil, errWorkloadProof
	}
	return &workloadProof{olderSeen: map[int]bool{}, newerSeen: map[int]bool{}}, nil
}

func (p *workloadProof) ExpectOpen(index int) error {
	if p.phase != proofOpening || p.expecting || index != p.openCount || index >= benchmarkThreadCount {
		return errWorkloadProof
	}
	p.expecting = true
	return nil
}

func (p *workloadProof) Observe(frame benchmarkFrame) error {
	if !frame.Completed {
		return nil
	}
	switch p.phase {
	case proofOpening:
		return p.observeOpen(frame)
	case proofOlder, proofNewer:
		if frame.ConversationID != syntheticConversationID(benchmarkThreadCount-1) {
			return errWorkloadProof
		}
		if len(frame.VisibleMessageIDs) == 0 {
			return nil // a completed loading/empty viewport is not progress
		}
		ordinals, oldest, newest, err := parseFrameOrdinals(frame)
		if err != nil {
			return err
		}
		if newest > p.previousWindowOldest || oldest < p.previousWindowNewest {
			return errWorkloadProof // a page transition cannot skip the previous RAM window
		}
		if p.phase == proofOlder && (oldest < p.previousWindowOldest || newest < p.previousWindowNewest) {
			return errWorkloadProof
		}
		if p.phase == proofNewer && (oldest > p.previousWindowOldest || newest > p.previousWindowNewest) {
			return errWorkloadProof
		}
		olderStep := oldest - p.previousWindowOldest
		newerStep := p.previousWindowNewest - newest
		p.previousWindowOldest, p.previousWindowNewest = oldest, newest
		if p.phase == proofOlder {
			if olderStep >= config.PageSize {
				p.olderPageStepSeen = true
			}
			for _, ordinal := range ordinals {
				p.olderSeen[ordinal] = true
				p.olderEndpoint = max(p.olderEndpoint, ordinal)
			}
			if p.olderPageStepSeen && oldest >= p.startWindowOldest+config.WindowMaxMessages &&
				newest > p.startWindowNewest && p.olderEndpoint > p.startWindowOldest {
				p.olderPaged = true
			}
			p.olderEndWindowNewest, p.olderEndWindowOldest = newest, oldest
			return nil
		}
		if newerStep >= config.PageSize {
			p.newerPageStepSeen = true
		}
		for _, ordinal := range ordinals {
			p.newerSeen[ordinal] = true
			p.newerEndpoint = min(p.newerEndpoint, ordinal)
		}
		if p.newerPageStepSeen && newest <= p.olderEndWindowNewest-config.WindowMaxMessages &&
			oldest < p.olderEndWindowOldest && p.newerEndpoint < p.olderEndWindowNewest {
			p.newerPaged = true
		}
		return nil
	default:
		return nil
	}
}

func (p *workloadProof) observeOpen(frame benchmarkFrame) error {
	if !p.expecting {
		return nil
	}
	if frame.ConversationID == "" {
		return nil // the previous placeholder may still be on screen
	}
	if frame.ConversationID != syntheticConversationID(p.openCount) {
		if p.openCount > 0 && frame.ConversationID == syntheticConversationID(p.openCount-1) {
			return nil // a completed frame of the previously open thread
		}
		return errWorkloadProof
	}
	if len(frame.VisibleMessageIDs) == 0 {
		return nil
	}
	ordinals, oldest, newest, err := parseFrameOrdinals(frame)
	if err != nil {
		return err
	}
	if len(ordinals) == 0 {
		return nil
	}
	minOrdinal := syntheticMessageCount
	for _, ordinal := range ordinals {
		minOrdinal = min(minOrdinal, ordinal)
	}
	p.openOrdinals[p.openCount] = minOrdinal
	p.openCount++
	p.expecting = false
	if p.openCount == benchmarkThreadCount {
		if minOrdinal > newestOrdinalRange {
			return errWorkloadProof
		}
		p.startOrdinal = minOrdinal
		p.startWindowOldest = oldest
		p.startWindowNewest = newest
		p.previousWindowOldest, p.previousWindowNewest = oldest, newest
		p.phase = proofAwaitOlder
	}
	return nil
}

func (p *workloadProof) BeginOlder() error {
	if p.phase != proofAwaitOlder || p.openCount != benchmarkThreadCount {
		return errWorkloadProof
	}
	p.phase = proofOlder
	return nil
}

func (p *workloadProof) BeginNewer() error {
	if p.phase != proofOlder || !p.OlderReady() {
		return errWorkloadProof
	}
	p.phase = proofNewer
	p.newerEndpoint = syntheticMessageCount
	return nil
}

func (p *workloadProof) Finish() error {
	if p.phase != proofNewer || !p.NewerReady() {
		return errWorkloadProof
	}
	p.phase = proofComplete
	return nil
}

func (p *workloadProof) OpenCount() int { return p.openCount }
func (p *workloadProof) Phase() string {
	switch p.phase {
	case proofOpening:
		return "opening"
	case proofAwaitOlder:
		return "await_older"
	case proofOlder:
		return "older"
	case proofNewer:
		return "newer"
	default:
		return "complete"
	}
}
func (p *workloadProof) OlderCount() int  { return len(p.olderSeen) }
func (p *workloadProof) NewerCount() int  { return len(p.newerSeen) }
func (p *workloadProof) OlderPaged() bool { return p.olderPaged }
func (p *workloadProof) NewerPaged() bool { return p.newerPaged }
func (p *workloadProof) OlderReady() bool {
	return p.phase >= proofOlder && len(p.olderSeen) >= benchmarkScrollProof &&
		p.olderEndpoint-p.startOrdinal >= benchmarkScrollProof && p.olderPaged
}
func (p *workloadProof) NewerReady() bool {
	return p.phase >= proofNewer && len(p.newerSeen) >= benchmarkScrollProof &&
		p.newerEndpoint <= p.startOrdinal+newestOrdinalRange && p.newerPaged
}

func syntheticConversationID(index int) string { return fmt.Sprintf("bench-conv-%03d", index) }

func parseFrameOrdinals(frame benchmarkFrame) ([]int, int, int, error) {
	if frame.ConversationID == "" || len(frame.VisibleMessageIDs) == 0 ||
		frame.WindowOldestID == "" || frame.WindowNewestID == "" {
		return nil, 0, 0, errWorkloadProof
	}
	ordinals := make([]int, 0, len(frame.VisibleMessageIDs))
	for _, id := range frame.VisibleMessageIDs {
		ordinal, err := parseSyntheticOrdinal(frame.ConversationID, id)
		if err != nil {
			return nil, 0, 0, err
		}
		ordinals = append(ordinals, ordinal)
	}
	oldest, err := parseSyntheticOrdinal(frame.ConversationID, frame.WindowOldestID)
	if err != nil {
		return nil, 0, 0, err
	}
	newest, err := parseSyntheticOrdinal(frame.ConversationID, frame.WindowNewestID)
	if err != nil {
		return nil, 0, 0, err
	}
	if newest > oldest || oldest-newest+1 > config.WindowMaxMessages ||
		frame.WindowMessageCount != oldest-newest+1 ||
		len(frame.WindowMessageIDs) != frame.WindowMessageCount {
		return nil, 0, 0, errWorkloadProof
	}
	for index, id := range frame.WindowMessageIDs {
		ordinal, err := parseSyntheticOrdinal(frame.ConversationID, id)
		if err != nil || ordinal != oldest-index {
			return nil, 0, 0, errWorkloadProof
		}
	}
	for _, ordinal := range ordinals {
		if ordinal < newest || ordinal > oldest {
			return nil, 0, 0, errWorkloadProof
		}
	}
	return ordinals, oldest, newest, nil
}

func parseSyntheticOrdinal(convID, id string) (int, error) {
	prefix := convID + "-m"
	if !strings.HasPrefix(id, prefix) || len(id) != len(prefix)+5 {
		return 0, errWorkloadProof
	}
	raw := strings.TrimPrefix(id, prefix)
	ordinal, err := strconv.Atoi(raw)
	if err != nil || ordinal < 0 || ordinal >= syntheticMessageCount ||
		fmt.Sprintf("%05d", ordinal) != raw {
		return 0, errWorkloadProof
	}
	return ordinal, nil
}
