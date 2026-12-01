package view

// Several machines, one active (docs/architecture.md §15). The view reads the
// connection from Status:
//
//   - Paused: State == domain.StateActiveElsewhere. Cause says why:
//     CauseStartedPaused (every launch with a session: the app never connects
//     by itself), CauseDisplaced (another device took the session), or
//     CauseTakeOverFailed (the phone did not confirm "Use here"; say "The
//     phone did not confirm. Try again."). The cache stays readable; the
//     composer is off and Send queues nothing. Offer "Use here" (UseHere).
//   - TakingOver: State == domain.StateTakingOver, after UseHere, until Ready
//     or Paused{CauseTakeOverFailed} (config.TakeOverTimeout). Show a spinner;
//     no second UseHere.
//   - Active: every other paired state, as before.
//
// Reconnect does nothing while paused: only UseHere leaves it (R-MM-3).

// PausedText is the status bar line while paused (ADR §15.4).
const PausedText = "Paused: Messages is active on another device."

// PausedComposerHint replaces the composer while paused.
const PausedComposerHint = "Paused. Use here to send."

// TakeOverFailedText is the notice after CauseTakeOverFailed.
const TakeOverFailedText = "The phone did not confirm. Try again."

// ForeignSessionText is BannerForeignSession (R-MM-2, F16).
const ForeignSessionText = "This session belongs to another computer. Pair this one."
