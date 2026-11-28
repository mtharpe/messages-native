// Package store is the small RAM window over the encrypted cache
// (docs/architecture.md §11.7): the conversation list, and up to
// config.WindowThreads thread windows of at most config.WindowMaxMessages
// decrypted messages each (LRU). Everything else stays sealed on disk.
// It is mutex-guarded; the app Controller is its only writer.
package store
