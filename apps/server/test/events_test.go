package test

import (
	"bufio"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	fh "github.com/thekujie/server/internal/delivery/http"
)

// serve runs the app on a random port; SSE needs a real socket.
func serve(t *testing.T, poll, beat time.Duration) (*fiber.App, string) {
	t.Helper()
	oldPoll, oldBeat := fh.SSEPoll, fh.SSEHeartbeat
	fh.SSEPoll, fh.SSEHeartbeat = poll, beat
	app := orderApp(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go app.Listener(ln)
	t.Cleanup(func() { app.Shutdown(); fh.SSEPoll, fh.SSEHeartbeat = oldPoll, oldBeat })
	return app, "http://" + ln.Addr().String()
}

func openStream(t *testing.T, base, token string) (*http.Response, *bufio.Reader) {
	t.Helper()
	req, _ := http.NewRequest("GET", base+"/api/v1/staff/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp, bufio.NewReader(resp.Body)
}

// lama: TestSyncSSESignalsChange (the old test also read through a real server)
func TestSyncSSESignalsChange(t *testing.T) {
	app, base := serve(t, 100*time.Millisecond, 300*time.Millisecond)
	token := login(t, app, "cashier")
	resp, reader := openStream(t, base, token)
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %q", ct)
	}
	if ce := resp.Header.Get("Content-Encoding"); ce != "" {
		t.Fatalf("stream must not be compressed: %q", ce)
	}
	line, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(line, "ready") {
		t.Fatalf("ready event missing: %q err=%v", line, err)
	}
	// trigger a change through the same database
	exec(t, `update publication_state set position=position+1`)
	exec(t, `insert into change_log(position,entity_type,entity_id,operation,payload) select position,'order','x','upsert','{}' from publication_state`)
	done := make(chan string, 1)
	go func() {
		got := false
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				done <- "err:" + err.Error()
				return
			}
			if strings.HasPrefix(line, "data:") && got {
				done <- line
				return
			}
			if strings.HasPrefix(line, "event:") {
				got = strings.Contains(line, "changes_available")
			}
		}
	}()
	select {
	case got := <-done:
		if !strings.Contains(got, "cursor") {
			t.Fatalf("unexpected signal: %q", got)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("no changes_available within 8s")
	}
}

func TestSSEHeartbeatAuthAndNoLeak(t *testing.T) {
	app, base := serve(t, time.Hour, 50*time.Millisecond)
	r, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Get(base + "/api/v1/staff/events")
	if err != nil || r.StatusCode != 401 {
		t.Fatalf("anonymous = %v %v", r, err)
	}
	r.Body.Close()
	token := login(t, app, "cashier")
	before := runtime.NumGoroutine()
	for i := 0; i < 5; i++ {
		resp, reader := openStream(t, base, token)
		if l, _ := reader.ReadString('\n'); !strings.Contains(l, "ready") {
			t.Fatalf("ready = %q", l)
		}
		var ping bool
		for j := 0; j < 6 && !ping; j++ {
			l, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			ping = strings.HasPrefix(l, ": ping")
		}
		if !ping {
			t.Fatal("no heartbeat")
		}
		resp.Body.Close() // client gone: the next flush fails and the writer returns
	}
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+2 {
		t.Fatalf("goroutines leaked: before=%d after=%d", before, n)
	}
}
