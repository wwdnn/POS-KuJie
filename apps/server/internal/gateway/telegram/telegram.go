// Package telegram sends operator alerts to the Telegram bot. Best-effort by design (NFR31).
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type Gateway struct {
	client *http.Client
	url    string
	chatID string

	mu      sync.Mutex
	alerts  map[string]bool
	lastErr string
}

func New(url, chatID string) *Gateway {
	return &Gateway{client: &http.Client{Timeout: 10 * time.Second}, url: url, chatID: chatID, alerts: map[string]bool{}}
}

// Alert sends only state transitions: detected once and recovered once.
func (g *Gateway) Alert(ctx context.Context, key, detail string, active bool) error {
	if key == "" {
		return fmt.Errorf("alert key is required")
	}
	g.mu.Lock()
	previous := g.alerts[key]
	if previous == active {
		g.mu.Unlock()
		return nil // no duplicate reminder (NFR30)
	}
	g.alerts[key] = active
	g.mu.Unlock()
	// A failed send must not look delivered: put the old state back so the next sample retries the
	// same transition instead of swallowing it.
	err := g.SendAlert(ctx, key, detail, active)
	if err != nil {
		g.mu.Lock()
		g.alerts[key] = previous
		g.mu.Unlock()
	}
	return err
}

// SendAlert posts one notice with no memory of earlier ones. The worker uses it because each
// outbox job is already one deduplicated transition.
func (g *Gateway) SendAlert(ctx context.Context, key, detail string, active bool) error {
	if g.url == "" || g.chatID == "" {
		err := fmt.Errorf("Telegram destination is not configured")
		g.record(err)
		return err
	}
	state := "PULIH"
	if active {
		state = "GANGGUAN"
	}
	body, _ := json.Marshal(map[string]string{"chat_id": g.chatID, "text": fmt.Sprintf("The Kujie %s: %s — %s", state, key, detail)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(req)
	if err != nil {
		g.record(err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		err = fmt.Errorf("Telegram returned HTTP %d", resp.StatusCode)
		g.record(err)
		return err
	}
	g.mu.Lock()
	g.lastErr = ""
	g.mu.Unlock()
	return nil
}

func (g *Gateway) record(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lastErr = err.Error()
}

// Status returns the active alerts and the last error ("" when healthy).
func (g *Gateway) Status() (active map[string]bool, lastErr string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	active = make(map[string]bool, len(g.alerts))
	for k, v := range g.alerts {
		active[k] = v
	}
	return active, g.lastErr
}
