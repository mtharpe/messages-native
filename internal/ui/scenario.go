package ui

import (
	"fmt"
	"os"
	"time"

	"fyne.io/fyne/v2"
)

// Scenario drives the window by itself, with no mouse or keyboard, so memory
// can be measured on a real GPU session (QA #16). It is reachable only
// through WithScenario: the release binary never references it, so the Go
// linker leaves it out. It shows nothing new and sends nothing anywhere.
type Scenario struct {
	// Threads is how many conversations are opened, in list order, in turn.
	Threads int
	// ScrollsPerThread scrolls each thread to the top that many times, which
	// pages older messages in (as a user scrolling up would).
	ScrollsPerThread int
	// Step is the pause between actions. Default: defaultScenarioStep.
	Step time.Duration
	// Exit quits the app when the scenario is done.
	Exit bool
}

// Scenario defaults and limits.
const (
	defaultScenarioStep = 300 * time.Millisecond
	// scenarioReadySteps bounds each wait (list shown, thread loaded).
	scenarioReadySteps = 100
	// scenarioDoneLine is printed on stderr when the scenario finishes, so a
	// measuring script knows when to sample /proc/<pid>/smaps_rollup.
	scenarioDoneLine = "scenario: done"
	scenarioGaveUp   = "scenario: gave up waiting for the UI"
)

// WithScenario runs sc once the window is shown (development and QA only).
func WithScenario(sc Scenario) Option {
	if sc.Step <= 0 {
		sc.Step = defaultScenarioStep
	}
	return func(o *runOptions) {
		o.afterShow = func(s *shell) {
			go func() {
				ok := runScenario(s, sc, fyne.DoAndWait, time.Sleep)
				line := scenarioDoneLine
				if !ok {
					line = scenarioGaveUp
				}
				fmt.Fprintln(os.Stderr, line)
				if sc.Exit {
					fyne.Do(fyne.CurrentApp().Quit)
				}
			}()
		}
	}
}

// runScenario performs sc. do runs a function on the UI goroutine and waits;
// pause waits between actions. It reports false if the UI never got ready.
func runScenario(s *shell, sc Scenario, do func(func()), pause func(time.Duration)) bool {
	if !waitUntil(do, pause, sc.Step, func() bool { return s.main != nil && len(s.main.list.items) > 0 }) {
		return false
	}
	for i := range sc.Threads {
		var convID string
		do(func() {
			l := s.main.list
			row := l.offset() + i%len(l.items)
			convID = l.items[row-l.offset()].ID
			l.list.Select(row)
		})
		if !waitUntil(do, pause, sc.Step, func() bool {
			t := s.main.thread
			return t.convID() == convID && firstMessageIndex(t.items) >= 0
		}) {
			return false
		}
		for range sc.ScrollsPerThread {
			do(func() { s.main.thread.list.ScrollToTop() })
			pause(sc.Step)
		}
	}
	return true
}

// waitUntil polls cond on the UI goroutine, at most scenarioReadySteps times.
func waitUntil(do func(func()), pause func(time.Duration), step time.Duration, cond func() bool) bool {
	for range scenarioReadySteps {
		ok := false
		do(func() { ok = cond() })
		if ok {
			return true
		}
		pause(step)
	}
	return false
}
