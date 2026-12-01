package domain

// ConnCause says why the connection is in a degraded state, so the UI can
// tell "Offline, showing saved messages" from a server or auth problem.
type ConnCause int

const (
	// CauseNone: no failure (normal states, user actions, phone offline).
	CauseNone ConnCause = iota
	// CauseNetwork: this computer cannot reach the server (DNS, dial, TLS,
	// no route, timeout).
	CauseNetwork
	// CauseServer: the server or relay failed (HTTP 5xx, protocol error).
	CauseServer
	// CauseAuth: the session was rejected (fatal auth error, revoked).
	CauseAuth
	// CauseDisplaced: paused because another device took the session
	// (BROWSER_INACTIVE).
	CauseDisplaced
	// CauseStartedPaused: paused because the app never connects at launch
	// (docs/architecture.md §15.3); set by the app.
	CauseStartedPaused
	// CauseTakeOverFailed: UseHere got no confirmation from the phone in time.
	CauseTakeOverFailed
)

var connCauseNames = map[ConnCause]string{
	CauseNone:    "None",
	CauseNetwork: "Network",
	CauseServer:  "Server",
	CauseAuth:    "Auth",

	CauseDisplaced:      "Displaced",
	CauseStartedPaused:  "StartedPaused",
	CauseTakeOverFailed: "TakeOverFailed",
}

func (c ConnCause) String() string {
	if name, ok := connCauseNames[c]; ok {
		return name
	}
	return "Unknown"
}
