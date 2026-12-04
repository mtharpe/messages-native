package main

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"messages-native/internal/ui"
)

const (
	programmaticStartTimeout  = 30 * time.Second
	programmaticStepTimeout   = 20 * time.Second
	programmaticMaxDuration   = 8 * time.Minute
	programmaticPollInterval  = 50 * time.Millisecond
	programmaticMaxSteps      = 1500 // bound only; visible proof decides success
	programmaticMaxStaleSteps = 20   // a tall row can consume several viewport steps
)

var errProgrammaticDriver = errors.New("synthetic programmatic viewport driver failed")

type programmaticActions interface {
	Open(int) bool
	PrepareOpen(int) bool
	Scroll(bool) bool
	AlignToOrdinal(int) bool
}

type programmaticDriver struct {
	proofPath   string
	controlPath string
	actions     programmaticActions
	pulse       int
	deadline    time.Time
}

var _ programmaticActions = (*ui.BenchmarkProgrammaticActions)(nil)

func runProgrammaticViewport(proofPath, controlPath string, actions programmaticActions) error {
	d := &programmaticDriver{proofPath: proofPath, controlPath: controlPath,
		actions: actions, deadline: time.Now().Add(programmaticMaxDuration)}
	if err := d.waitStart(); err != nil {
		return err
	}
	for index := 0; index < benchmarkThreadCount; index++ {
		if !actions.Open(index) {
			return fmt.Errorf("open_%d_rejected: %w", index, errProgrammaticDriver)
		}
		prepared := false
		prepareDeadline := time.Now().Add(programmaticStepTimeout)
		for time.Now().Before(prepareDeadline) && time.Now().Before(d.deadline) {
			if actions.PrepareOpen(index) {
				prepared = true
				break
			}
			time.Sleep(programmaticPollInterval)
		}
		if !prepared {
			return fmt.Errorf("open_%d_prepare: %w", index, errProgrammaticDriver)
		}
		if err := d.command(fmt.Sprintf("open=%d", index)); err != nil {
			return fmt.Errorf("open_%d_control: %w", index, err)
		}
		if err := d.waitValue("open_count", strconv.Itoa(index+1), programmaticStepTimeout); err != nil {
			return fmt.Errorf("open_%d_render: %w", index, err)
		}
	}
	for _, phase := range []struct {
		name  string
		key   string
		older bool
	}{
		{"older", "older_unique", true},
		{"newer", "newer_unique", false},
	} {
		if err := d.command(phase.name); err != nil {
			return err
		}
		if err := d.waitValue("phase", phase.name, programmaticStepTimeout); err != nil {
			return err
		}
		readyKey := phase.name + "_ready"
		staleSteps := 0
		for step := 0; step < programmaticMaxSteps; step++ {
			proof, err := d.snapshot()
			if err != nil {
				return err
			}
			if proof[readyKey] == "1" {
				break
			}
			before, err := strconv.Atoi(proof[phase.key])
			if err != nil || !actions.Scroll(phase.older) {
				return fmt.Errorf("%s_step_%d_rejected: %w", phase.name, step, errProgrammaticDriver)
			}
			d.pulse++
			if err := d.command(fmt.Sprintf("pulse=%d", d.pulse)); err != nil {
				return err
			}
			if err := d.waitValue("pulse_index", strconv.Itoa(d.pulse), programmaticStepTimeout); err != nil {
				return fmt.Errorf("%s_step_%d_capture: %w", phase.name, step, err)
			}
			afterProof, err := d.snapshot()
			if err != nil {
				return err
			}
			after, err := strconv.Atoi(afterProof[phase.key])
			if err != nil {
				return errProgrammaticDriver
			}
			if after > before {
				staleSteps = 0
			} else {
				staleSteps++
				if staleSteps >= programmaticMaxStaleSteps {
					if err := d.waitProgress(phase.key, before, programmaticStepTimeout); err != nil {
						return fmt.Errorf("%s_step_%d_stalled: %w", phase.name, step, err)
					}
					staleSteps = 0
				}
			}
			if !phase.older {
				beforeMin, beforeErr := strconv.Atoi(proof["frame_visible_min_ordinal"])
				afterMax, afterErr := strconv.Atoi(afterProof["frame_visible_max_ordinal"])
				if beforeErr == nil && afterErr == nil && beforeMin >= 0 && afterMax >= 0 &&
					afterMax < beforeMin-1 {
					if !actions.AlignToOrdinal(beforeMin) {
						return fmt.Errorf("newer_step_%d_gap_unavailable: %w", step, errProgrammaticDriver)
					}
					d.pulse++
					if err := d.command(fmt.Sprintf("pulse=%d", d.pulse)); err != nil {
						return err
					}
					if err := d.waitValue("pulse_index", strconv.Itoa(d.pulse), programmaticStepTimeout); err != nil {
						return fmt.Errorf("newer_step_%d_gap_capture: %w", step, err)
					}
					staleSteps = 0
				}
			}
		}
		proof, err := d.snapshot()
		if err != nil || proof[readyKey] != "1" {
			return errProgrammaticDriver
		}
	}
	if err := d.command("finish"); err != nil {
		return err
	}
	if err := d.waitValue("proof_status", "passed", programmaticStepTimeout); err != nil {
		return err
	}
	return nil
}
