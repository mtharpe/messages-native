package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const markerHeader = "membench synthetic cache"

type seedManifest struct {
	Conversations           int
	MessagesPerConversation int
}

// writeSeedManifest publishes the marker only after the encrypted seed store
// has been maintained and closed successfully.
func writeSeedManifest(dir string, manifest seedManifest) error {
	path := filepath.Join(dir, markerName)
	tmp := path + ".tmp"
	body := fmt.Sprintf("%s\nconversations=%d\nmessages_per_conversation=%d\n",
		markerHeader, manifest.Conversations, manifest.MessagesPerConversation)
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func readSeedManifest(dir string) (seedManifest, error) {
	path := filepath.Join(dir, markerName)
	info, err := os.Lstat(path)
	if err != nil {
		return seedManifest{}, fmt.Errorf("synthetic seed marker missing: %w", err)
	}
	if !info.Mode().IsRegular() {
		return seedManifest{}, fmt.Errorf("synthetic seed marker is not a regular file")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return seedManifest{}, err
	}
	lines := strings.Split(string(body), "\n")
	if len(lines) != 4 || lines[0] != markerHeader || lines[3] != "" {
		return seedManifest{}, fmt.Errorf("invalid synthetic seed marker")
	}
	convs, err := parseManifestCount(lines[1], "conversations=")
	if err != nil {
		return seedManifest{}, err
	}
	messages, err := parseManifestCount(lines[2], "messages_per_conversation=")
	if err != nil {
		return seedManifest{}, err
	}
	return seedManifest{Conversations: convs, MessagesPerConversation: messages}, nil
}

func parseManifestCount(line, prefix string) (int, error) {
	if !strings.HasPrefix(line, prefix) {
		return 0, fmt.Errorf("invalid synthetic seed dimension")
	}
	raw := strings.TrimPrefix(line, prefix)
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || strconv.Itoa(n) != raw {
		return 0, fmt.Errorf("invalid synthetic seed dimension")
	}
	return n, nil
}
