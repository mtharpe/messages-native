// Package gaiacookies reads the Google account cookies the user pastes for
// Google-account (Gaia) pairing (docs/architecture.md §14.3, docs/security.md
// R-GA-2). It accepts a browser "Copy as cURL" command or a JSON object of
// strings, keeps only the cookies named in config.GaiaCookieNames, and drops
// everything else without echoing it.
//
// The paste is a bearer credential for the whole Google account. This package
// has no Fyne and no network. It never keeps a reference to the paste, so the
// caller can zero it with clear(paste) right after Parse. Every intermediate
// copy of a value it makes as a []byte is zeroed before Parse returns. Go
// strings cannot be zeroed: the kept values live on as strings inside
// domain.GoogleCookies until Clear drops them (T8).
//
// Errors are fixed sentinels and never contain any part of the input.
package gaiacookies
