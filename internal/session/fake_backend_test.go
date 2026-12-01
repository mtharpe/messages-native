package session

import (
	"sync"

	"github.com/zalando/go-keyring"
)

// fakeBackend is an in-memory keychain with per-operation error injection.
type fakeBackend struct {
	mu        sync.Mutex
	values    map[string]string
	getErr    error
	getErrFor map[string]error // per account, checked after getErr
	setErr    error
	deleteErr error
	ops       []string
	// raceValue, when set, is what Set stores instead of its argument: it
	// imitates another process whose write landed last.
	raceValue string
}

func newFakeBackend() *fakeBackend { return &fakeBackend{values: map[string]string{}} }

func (f *fakeBackend) Get(service, account string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = append(f.ops, "get "+account)
	if f.getErr != nil {
		return "", f.getErr
	}
	if err := f.getErrFor[account]; err != nil {
		return "", err
	}
	v, ok := f.values[service+"/"+account]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (f *fakeBackend) Set(service, account, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = append(f.ops, "set "+account)
	if f.setErr != nil {
		return f.setErr
	}
	if f.raceValue != "" {
		value = f.raceValue
	}
	f.values[service+"/"+account] = value
	return nil
}

func (f *fakeBackend) Delete(service, account string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = append(f.ops, "delete "+account)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	key := service + "/" + account
	if _, ok := f.values[key]; !ok {
		return keyring.ErrNotFound
	}
	delete(f.values, key)
	return nil
}

func (f *fakeBackend) put(service, account, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[service+"/"+account] = value
}

func (f *fakeBackend) get(service, account string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.values[service+"/"+account]
	return v, ok
}

func (f *fakeBackend) countOps(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, o := range f.ops {
		if o == op {
			n++
		}
	}
	return n
}

// transientErr imitates a D-Bus / Secret Service failure whose text quotes data.
type transientErr struct{ msg string }

func (e transientErr) Error() string { return e.msg }
