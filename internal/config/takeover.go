package config

import "time"

// TakeOverTimeout is how long "Use here" waits for the phone to confirm the
// take-over (BROWSER_ACTIVE or first data) before the client pauses again with
// CauseTakeOverFailed (docs/architecture.md §15.2).
const TakeOverTimeout = 30 * time.Second
