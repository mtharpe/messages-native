package ui

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"messages-native/internal/domain"
)

func TestCleanBodyStripsSpoofing(t *testing.T) {
	in := "safe‮gnp.exe⁦x⁩\x00\x1b[31m\nnext\tline"
	got := cleanBody(in)
	for _, bad := range []string{"‮", "⁦", "⁩", "\x00", "\x1b"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q kept", bad)
		}
	}
	if !strings.Contains(got, "\nnext\tline") {
		t.Errorf("newline or tab lost: %q", got)
	}
}

func TestCleanBodyCapsLength(t *testing.T) {
	in := strings.Repeat("é", maxBodyBytes) // 2 bytes each
	got := cleanBody(in)
	if len(got) > maxBodyBytes+len(ellipsis) || !strings.HasSuffix(got, ellipsis) || !utf8.ValidString(got) {
		t.Fatalf("bad cap: len %d, valid %v", len(got), utf8.ValidString(got))
	}
}

func TestCleanLineIsOneLine(t *testing.T) {
	if got := cleanLine("a\nb\r\nc"); strings.ContainsAny(got, "\r\n") {
		t.Fatalf("line breaks kept: %q", got)
	}
}

func TestRelativeTime(t *testing.T) {
	now := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	cases := []struct {
		t    time.Time
		want string
	}{
		{time.Time{}, ""},
		{now.Add(-10 * time.Second), justNowText},
		{now.Add(-5 * time.Minute), "5 min"},
		{now.Add(-3 * time.Hour), "12:00"},
		{now.Add(-48 * time.Hour), "Thu"},
		{time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC), "Mar 4"},
		{time.Date(2025, 3, 4, 9, 0, 0, 0, time.UTC), "2025-03-04"},
	}
	for _, c := range cases {
		if got := relativeTime(now, c.t); got != c.want {
			t.Errorf("relativeTime(%v) = %q, want %q", c.t, got, c.want)
		}
	}
}

func TestStatusLine(t *testing.T) {
	if got := statusLine(testMsg(true, domain.StatusSending), "9:00"); got != statusTextSending {
		t.Errorf("sending: %q", got)
	}
	if got := statusLine(testMsg(false, domain.StatusDelivered), "9:00"); got != "9:00" {
		t.Errorf("incoming: %q", got)
	}
	if got := statusLine(testMsg(true, domain.StatusUnconfirmed), "9:00"); got != statusTextUnsure {
		t.Errorf("unconfirmed: %q", got)
	}
}

func testMsg(fromMe bool, status domain.MessageStatus) domain.Message {
	return domain.Message{FromMe: fromMe, Status: status}
}

func TestCleanLineDropsInvisibles(t *testing.T) {
	got := cleanLine("A\u200Blex\u2060 \uFEFFEx\u00ADam\u180Eple\uFFF9 \U0001F468\u200D\U0001F469")
	if got != "Alex Example \U0001F468\u200D\U0001F469" {
		t.Fatalf("got %q", got)
	}
}

func TestCleanKeepsJoiners(t *testing.T) {
	in := "\u0645\u06CC\u200C\u062E\u0648\u0627\u0647\u0645 \U0001F3F4\U000E0067\U000E0062\U000E007F"
	if got := cleanBody(in); got != in {
		t.Fatalf("ZWNJ or flag tags stripped: %q", got)
	}
}

func TestLineAndParagraphSeparators(t *testing.T) {
	if got := cleanBody("a\u2028b\u2029c"); got != "a\nb\nc" {
		t.Errorf("cleanBody: %q", got)
	}
	if got := cleanLine("a\u2028b\u2029c"); got != "a b c" {
		t.Errorf("cleanLine: %q", got)
	}
}

func TestCleanLineCapsLength(t *testing.T) {
	got := cleanLine(strings.Repeat("n", maxLineRunes*4))
	if utf8.RuneCountInString(got) != maxLineRunes+1 || !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("bad cap: %d runes", utf8.RuneCountInString(got))
	}
}

func TestTagsOnlyInsideFlags(t *testing.T) {
	flag := "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F"
	if got := cleanLine("Alice\U000E0041\U000E0042 " + flag + "\U000E0043"); got != "Alice "+flag {
		t.Fatalf("got %q", got)
	}
}
