package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Integrations is best-effort by design (NFR31): failures are recorded and
// returned, never coupled to transactions or closing.
type Integrations struct {
	client      *http.Client
	sheetsURL   string
	telegramURL string
	chatID      string

	mu       sync.Mutex
	exported map[string]time.Time
	alerts   map[string]bool
	lastErr  map[string]string
}

func NewIntegrations(sheetsURL, telegramURL, chatID string) *Integrations {
	return &Integrations{
		client:    &http.Client{Timeout: 10 * time.Second},
		sheetsURL: sheetsURL, telegramURL: telegramURL, chatID: chatID,
		exported: map[string]time.Time{}, alerts: map[string]bool{}, lastErr: map[string]string{},
	}
}

// ExportSession POSTs one complete session report. The session id is the
// idempotency key; a successful retry is skipped, a failed retry resends the
// same document (the receiver must upsert by session_id).
func (i *Integrations) ExportSession(ctx context.Context, sessionID string, report any) error {
	if sessionID == "" || i.sheetsURL == "" {
		return fmt.Errorf("Sheets destination is not configured")
	}
	i.mu.Lock()
	_, done := i.exported[sessionID]
	i.mu.Unlock()
	if done {
		return nil
	}
	body, err := json.Marshal(map[string]any{"session_id": sessionID, "report": report})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, i.sheetsURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", sessionID)
	resp, err := i.client.Do(req)
	if err != nil {
		i.recordError("sheets", err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		err = fmt.Errorf("Sheets returned HTTP %d", resp.StatusCode)
		i.recordError("sheets", err)
		return err
	}
	i.mu.Lock()
	i.exported[sessionID] = time.Now().UTC()
	delete(i.lastErr, "sheets")
	i.mu.Unlock()
	return nil
}

// Alert sends only state transitions: detected once and recovered once.
func (i *Integrations) Alert(ctx context.Context, key, detail string, active bool) error {
	if key == "" {
		return fmt.Errorf("alert key is required")
	}
	i.mu.Lock()
	previous := i.alerts[key]
	if previous == active {
		i.mu.Unlock()
		return nil // no duplicate reminder (NFR30)
	}
	i.alerts[key] = active
	i.mu.Unlock()
	// A failed send must not look delivered: put the old state back so the
	// next sample retries the same transition instead of swallowing it.
	err := i.SendAlert(ctx, key, detail, active)
	if err != nil {
		i.mu.Lock()
		i.alerts[key] = previous
		i.mu.Unlock()
	}
	return err
}

// SendAlert posts one notice with no memory of earlier ones. The worker uses it
// because each outbox job is already one deduplicated transition.
func (i *Integrations) SendAlert(ctx context.Context, key, detail string, active bool) error {
	if i.telegramURL == "" || i.chatID == "" {
		err := fmt.Errorf("Telegram destination is not configured")
		i.recordError("telegram", err)
		return err
	}
	state := "PULIH"
	if active {
		state = "GANGGUAN"
	}
	body, _ := json.Marshal(map[string]string{"chat_id": i.chatID, "text": fmt.Sprintf("The Kujie %s: %s — %s", state, key, detail)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, i.telegramURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := i.client.Do(req)
	if err != nil {
		i.recordError("telegram", err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		err = fmt.Errorf("Telegram returned HTTP %d", resp.StatusCode)
		i.recordError("telegram", err)
		return err
	}
	i.mu.Lock()
	delete(i.lastErr, "telegram")
	i.mu.Unlock()
	return nil
}

func (i *Integrations) recordError(name string, err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.lastErr[name] = err.Error()
}

func (i *Integrations) Status() map[string]any {
	i.mu.Lock()
	defer i.mu.Unlock()
	exported := make(map[string]time.Time, len(i.exported))
	for k, v := range i.exported {
		exported[k] = v
	}
	errs := make(map[string]string, len(i.lastErr))
	for k, v := range i.lastErr {
		errs[k] = v
	}
	return map[string]any{"exported_sessions": exported, "active_alerts": i.alerts, "errors": errs}
}
