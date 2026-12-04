package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (d *programmaticDriver) waitStart() error {
	deadline := time.Now().Add(programmaticStartTimeout)
	for time.Now().Before(deadline) && time.Now().Before(d.deadline) {
		if !privateRegularFile(d.controlPath) {
			return errProgrammaticDriver
		}
		command, err := os.ReadFile(d.controlPath)
		if err != nil || len(command) > 32 {
			return errProgrammaticDriver
		}
		if strings.TrimSpace(string(command)) == "start" {
			return nil
		}
		time.Sleep(programmaticPollInterval)
	}
	return errProgrammaticDriver
}

func (d *programmaticDriver) command(command string) error {
	if !privateRegularFile(d.controlPath) {
		return errProgrammaticDriver
	}
	tmp, err := os.CreateTemp(filepath.Dir(d.controlPath), ".control-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(command + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), d.controlPath)
}

func (d *programmaticDriver) snapshot() (map[string]string, error) {
	if !privateRegularFile(d.proofPath) {
		return nil, errProgrammaticDriver
	}
	data, err := os.ReadFile(d.proofPath)
	if err != nil || len(data) > 4096 {
		return nil, errProgrammaticDriver
	}
	proof := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			proof[key] = value
		}
	}
	if proof["proof_status"] == "failed" {
		return nil, errProgrammaticDriver
	}
	return proof, nil
}

func (d *programmaticDriver) waitValue(key, expected string, timeout time.Duration) error {
	return d.waitUntil(timeout, func(proof map[string]string) bool { return proof[key] == expected })
}

func (d *programmaticDriver) waitProgress(key string, before int, timeout time.Duration) error {
	return d.waitUntil(timeout, func(proof map[string]string) bool {
		value, err := strconv.Atoi(proof[key])
		return err == nil && value > before
	})
}

func (d *programmaticDriver) waitUntil(timeout time.Duration, done func(map[string]string) bool) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) && time.Now().Before(d.deadline) {
		proof, err := d.snapshot()
		if err != nil {
			return err
		}
		if done(proof) {
			return nil
		}
		time.Sleep(programmaticPollInterval)
	}
	return errProgrammaticDriver
}
