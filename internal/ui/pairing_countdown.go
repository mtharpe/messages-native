package ui

import (
	"fmt"
	"time"
)

// countdownTick is how often the emoji countdown is redrawn.
const countdownTick = time.Second

// countdownTicker redraws the emoji countdown until stopped.
type countdownTicker struct {
	done chan struct{}
}

// startCountdown shows the time left to tap the emoji, to GaiaUpdate.Deadline.
func (v *pairingView) startCountdown() {
	v.stopCountdown()
	if v.expires.IsZero() {
		v.countdown.Hide()
		return
	}
	t := &countdownTicker{done: make(chan struct{})}
	v.ticker = t
	v.updateCountdown()
	go func() {
		tick := time.NewTicker(countdownTick)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				v.run(func() {
					if v.ticker == t {
						v.updateCountdown()
					}
				})
			case <-t.done:
				return
			}
		}
	}()
}

func (v *pairingView) stopCountdown() {
	if v.ticker != nil {
		close(v.ticker.done)
		v.ticker = nil
	}
}

func (v *pairingView) updateCountdown() {
	v.countdown.SetText(countdownText(v.expires.Sub(v.now())))
}

// countdownText is "Time left: m:ss", never below zero.
func countdownText(left time.Duration) string {
	secs := max(int(left.Round(time.Second)/time.Second), 0)
	return fmt.Sprintf(countdownTemplate, secs/60, secs%60)
}
