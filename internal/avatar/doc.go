// Package avatar turns contact-photo bytes from the phone into a small
// thumbnail we trust (docs/architecture.md §13.3, docs/security.md R-IN-5).
//
// The phone's bytes are untrusted. They are decoded only here, never by Fyne
// and never through image.Decode (which dispatches to every decoder any
// dependency registered). Process checks, in this order and always on the same
// in-memory slice: the size, the magic bytes (JPEG or PNG only), the header's
// dimensions before any pixel buffer exists, then decodes under recover,
// re-checks the decoded bounds, crops to a centred square, scales to
// config.AvatarSide and re-encodes as JPEG. Only that JPEG is ever stored or
// shown, so EXIF (GPS included) never survives. Decode reads it back for the
// UI with the same limits.
//
// Every failure is "no photo" (ErrNoPhoto); the wrapped reason lets the
// caller count rejections without logging any content.
package avatar
