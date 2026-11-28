package ui

import (
	"strconv"
	"time"
)

// Thresholds for relative times in the conversation list.
const (
	justNowWindow = time.Minute
	minutesWindow = time.Hour
	weekWindow    = 7 * 24 * time.Hour
)

// Layouts used by relativeTime and bubble timestamps.
const (
	clockLayout     = "15:04"
	weekdayLayout   = "Mon"
	monthDayLayout  = "Jan 2"
	fullDateLayout  = "2006-01-02"
	justNowText     = "Now"
	minutesTemplate = " min"
)

// relativeTime is the short time of a conversation row: "Now", "5 min",
// "14:05" (today), "Mon" (this week), "Nov 3" (this year), else the date.
func relativeTime(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	age := now.Sub(t)
	switch {
	case age < justNowWindow:
		return justNowText
	case age < minutesWindow:
		return strconv.Itoa(int(age/time.Minute)) + minutesTemplate
	case sameDay(now, t):
		return t.Format(clockLayout)
	case age < weekWindow:
		return t.Format(weekdayLayout)
	case now.Year() == t.Year():
		return t.Format(monthDayLayout)
	default:
		return t.Format(fullDateLayout)
	}
}

// bubbleTime is the time under a bubble: the clock today, otherwise with the date.
func bubbleTime(now, t time.Time) string {
	if sameDay(now, t) {
		return t.Format(clockLayout)
	}
	if now.Year() == t.Year() {
		return t.Format(monthDayLayout + ", " + clockLayout)
	}
	return t.Format(fullDateLayout + " " + clockLayout)
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.In(a.Location()).Date()
	return ay == by && am == bm && ad == bd
}
