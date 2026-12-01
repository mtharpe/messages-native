package domain

// ConnState is the connection state of a Messenger, as shown in the status bar.
type ConnState int

const (
	// StateUnpaired: no session. Also the state after a fatal auth error or a
	// pairing revoked from the phone.
	StateUnpaired ConnState = iota
	// StatePairing: a QR code is on screen, waiting for the phone to scan it.
	StatePairing
	// StateConnecting: a session exists and the connection is being opened.
	StateConnecting
	// StateReady: connected; lists, fetches and sends work.
	StateReady
	// StateReconnecting: a transient listen error; the client retries by itself.
	StateReconnecting
	// StatePhoneOffline: connected to the relay, but the phone does not respond.
	StatePhoneOffline
	// StateActiveElsewhere is PAUSED (docs/architecture.md §15.2): the client
	// is disconnected and keeps its session; ConnStateChanged.Cause says why
	// (CauseDisplaced, CauseStartedPaused, CauseTakeOverFailed). Nothing
	// leaves it but Messenger.UseHere (R-MM-3).
	StateActiveElsewhere
	// StateError: an error the client does not recover from by itself. With
	// CauseNetwork or CauseServer (e.g. offline at launch) the app may call
	// Connect again later; the session is kept.
	StateError
	// StateTakingOver: UseHere is connecting to take the session back. It ends
	// in StateReady once the phone confirms, or StateActiveElsewhere with
	// CauseTakeOverFailed after config.TakeOverTimeout.
	StateTakingOver
)

var connStateNames = map[ConnState]string{
	StateUnpaired:        "Unpaired",
	StatePairing:         "Pairing",
	StateConnecting:      "Connecting",
	StateReady:           "Ready",
	StateReconnecting:    "Reconnecting",
	StatePhoneOffline:    "PhoneOffline",
	StateActiveElsewhere: "ActiveElsewhere",
	StateError:           "Error",
	StateTakingOver:      "TakingOver",
}

// AllConnStates lists every state, in declaration order.
func AllConnStates() []ConnState {
	return []ConnState{
		StateUnpaired, StatePairing, StateConnecting, StateReady,
		StateReconnecting, StatePhoneOffline, StateActiveElsewhere, StateError,
		StateTakingOver,
	}
}

func (s ConnState) String() string {
	if name, ok := connStateNames[s]; ok {
		return name
	}
	return "Unknown"
}
