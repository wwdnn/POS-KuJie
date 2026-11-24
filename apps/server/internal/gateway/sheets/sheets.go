// Package sheets posts finished session reports to the Google Sheets webhook. Best-effort by design
// (NFR31): failures are recorded and returned, never coupled to transactions or closing.
package sheets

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

	mu       sync.Mutex
	exported map[string]time.Time
	lastErr  string
}

func New(url string) *Gateway {
	return &Gateway{client: &http.Client{Timeout: 10 * time.Second}, url: url, exported: map[string]time.Time{}}
}

// ExportSession POSTs one complete session report. The session id is the idempotency key; a
// successful retry is skipped, a failed retry resends the same document (the receiver must upsert
// by session_id).
func (g *Gateway) ExportSession(ctx context.Context, sessionID string, report any) error {
	if sessionID == "" || g.url == "" {
		return fmt.Errorf("Sheets destination is not configured")
	}
	g.mu.Lock()
	_, done := g.exported[sessionID]
	g.mu.Unlock()
	if done {
		return nil
	}
	body, err := json.Marshal(map[string]any{"session_id": sessionID, "report": report})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", sessionID)
	resp, err := g.client.Do(req)
	if err != nil {
		g.record(err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		err = fmt.Errorf("Sheets returned HTTP %d", resp.StatusCode)
		g.record(err)
		return err
	}
	g.mu.Lock()
	g.exported[sessionID] = time.Now().UTC()
	g.lastErr = ""
	g.mu.Unlock()
	return nil
}

func (g *Gateway) record(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lastErr = err.Error()
}

// Status returns the exported sessions and the last error ("" when healthy).
func (g *Gateway) Status() (exported map[string]time.Time, lastErr string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	exported = make(map[string]time.Time, len(g.exported))
	for k, v := range g.exported {
		exported[k] = v
	}
	return exported, g.lastErr
}
