package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

var ErrEpoch = errors.New("cursor epoch mismatch")

const (
	MaxPushBatch   = 25
	MaxChangesPage = 100
	MaxListeners   = 20
)

type Change struct {
	Position int64           `json:"position"`
	Type     string          `json:"type"`
	ID       string          `json:"id"`
	Version  int64           `json:"version"`
	Data     json.RawMessage `json:"data"`
}

type SyncFeed struct {
	mu        sync.Mutex
	epoch     string
	changes   []Change
	listeners map[chan struct{}]struct{}
}

func NewSyncFeed() *SyncFeed {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return &SyncFeed{epoch: hex.EncodeToString(b), listeners: map[chan struct{}]struct{}{}}
}

func (f *SyncFeed) Epoch() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.epoch
}

// Append records one committed change and wakes SSE listeners.
// Position is assigned inside the same lock that appends, so cursor order
// equals commit order for this single-node store.
func (f *SyncFeed) Append(changeType, id string, version int64, data any) {
	if f == nil || data == nil {
		return
	}
	body, err := json.Marshal(data)
	if err != nil {
		return
	}
	f.mu.Lock()
	f.changes = append(f.changes, Change{Position: int64(len(f.changes)) + 1, Type: changeType, ID: id, Version: version, Data: body})
	f.mu.Unlock()
	f.Signal()
}

func (f *SyncFeed) Cursor() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cursorLocked()
}

func (f *SyncFeed) cursorLocked() string {
	return fmt.Sprintf("%s:%d", f.epoch, len(f.changes))
}

func parseCursor(cursor, epoch string) (int64, error) {
	i := strings.LastIndex(cursor, ":")
	if i < 0 {
		return 0, ErrEpoch
	}
	pos, err := strconv.ParseInt(cursor[i+1:], 10, 64)
	if err != nil || cursor[:i] != epoch || pos < 0 {
		return 0, ErrEpoch
	}
	return pos, nil
}

func (f *SyncFeed) Since(cursor string, limit int) ([]Change, string, bool, error) {
	if limit <= 0 || limit > MaxChangesPage {
		limit = MaxChangesPage
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	pos := int64(0)
	if cursor != "" {
		var err error
		if pos, err = parseCursor(cursor, f.epoch); err != nil {
			return nil, "", false, err
		}
	}
	var out []Change
	for _, c := range f.changes {
		if c.Position > pos {
			out = append(out, c)
		}
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	last := pos
	if len(out) > 0 {
		last = out[len(out)-1].Position
	}
	return out, fmt.Sprintf("%s:%d", f.epoch, last), hasMore, nil
}

func (f *SyncFeed) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	f.mu.Lock()
	if len(f.listeners) >= MaxListeners {
		f.mu.Unlock()
		return nil, nil
	}
	f.listeners[ch] = struct{}{}
	f.mu.Unlock()
	return ch, func() {
		f.mu.Lock()
		delete(f.listeners, ch)
		f.mu.Unlock()
	}
}

func (f *SyncFeed) Signal() {
	f.mu.Lock()
	listeners := make([]chan struct{}, 0, len(f.listeners))
	for ch := range f.listeners {
		listeners = append(listeners, ch)
	}
	f.mu.Unlock()
	for _, ch := range listeners {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

type SyncOutcome struct {
	ActionID        string `json:"action_id"`
	Outcome         string `json:"outcome"`
	BusinessApplied bool   `json:"business_applied"`
	DurablyArchived bool   `json:"durably_archived"`
	Code            string `json:"code,omitempty"`
}

// SyncPushTypes is the allowlist of staff actions accepted through sync/push.
// Admin online-only actions are deliberately absent.
func SyncPushTypes() map[string]bool {
	return map[string]bool{
		"menu.set_availability":  true,
		"work.record_production": true,
		"work.record_dispatch":   true,
		"work.record_delivery":   true,
		"emergency.match_note":   true,
		"order.record_issue":     true,
		"order.record_cash_sale": true,
		"payment.record_cash":    true,
		"cash.record_movement":   true,
	}
}

func OutcomesFor(err error) SyncOutcome {
	switch {
	case err == nil:
		return SyncOutcome{Outcome: "accepted", BusinessApplied: true, DurablyArchived: true}
	case errors.Is(err, ErrDuplicate):
		return SyncOutcome{Outcome: "duplicate", BusinessApplied: true, DurablyArchived: true}
	case errors.Is(err, ErrEpoch):
		return SyncOutcome{Outcome: "rejected", BusinessApplied: false, DurablyArchived: true, Code: "CURSOR_EXPIRED"}
	case errors.Is(err, ErrInvalid):
		return SyncOutcome{Outcome: "rejected", BusinessApplied: false, DurablyArchived: true, Code: "INVALID_INPUT"}
	case errors.Is(err, ErrDrawerShort):
		return SyncOutcome{Outcome: "rejected", BusinessApplied: false, DurablyArchived: true, Code: "INSUFFICIENT_TENDER"}
	default:
		return SyncOutcome{Outcome: "conflict", BusinessApplied: false, DurablyArchived: true, Code: "VERSION_CONFLICT"}
	}
}
