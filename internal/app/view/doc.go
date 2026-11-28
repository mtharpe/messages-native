// Package view is the contract between the Fyne views (internal/ui) and the
// app Controller (internal/app, ticket #6). It lives under app so the core never depends on
// the UI tree; internal/ui imports it. It has no Fyne dependency, so the
// Controller can implement Backend without importing any UI code.
//
// The views only read snapshots (Status, Conversations, Thread) and call
// fire-and-forget actions. The Backend tells them that something changed
// through a Listener; the views then re-read the snapshots on the Fyne
// goroutine (fyne.Do). No libgm or gmproto type ever appears here.
package view
