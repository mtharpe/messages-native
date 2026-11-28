// Package harden applies process hardening at startup (docs/security.md
// R-PR-1, R-PR-3): no core dumps, no same-user ptrace or /proc/<pid>/mem
// reads on Linux, and a single running instance per user.
package harden
