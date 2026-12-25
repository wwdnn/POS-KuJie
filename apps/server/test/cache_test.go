package test

import (
	"github.com/gofiber/fiber/v2"
	osexec "os/exec"
	"strings"
	"testing"
)

func orderApp0(t *testing.T, url string) *fiber.App {
	t.Helper()
	t.Setenv("REDIS_URL", url)
	return orderApp(t)
}

func TestCacheCatalogServedFromRedisAndRefreshedOnWrite(t *testing.T) {
	if out, err := osexec.Command("redis-cli", "-n", "15", "ping").Output(); err != nil || !strings.Contains(string(out), "PONG") {
		t.Skip("redis not running")
	}
	osexec.Command("redis-cli", "-n", "15", "flushdb").Run()
	app := orderApp0(t, "redis://127.0.0.1:6379/15")
	admin, _ := loginAsBoth(t, app)
	get := func() string { _, b := do(t, app, "GET", "/api/v1/customer/catalog", "", ""); return b }
	if !strings.Contains(get(), `"available":true`) {
		t.Fatal("seed menu must be available")
	}
	exec(t, `update menu_items set available=false where id='m1'`) // bypasses the app on purpose
	if !strings.Contains(get(), `"available":true`) {
		t.Fatal("second read must come from redis (stale after a raw DB write)")
	}
	if code, b := act1(t, app, admin, "menu.set_availability", map[string]any{"menu_id": "m1", "available": true, "expected_version": 1}); code != 200 {
		t.Fatalf("action = %d %s", code, b)
	}
	if code, b := act1(t, app, admin, "menu.set_availability", map[string]any{"menu_id": "m1", "available": false, "expected_version": 2}); code != 200 {
		t.Fatalf("action2 = %d %s", code, b)
	}
	if !strings.Contains(get(), `"available":false`) {
		t.Fatal("write must refresh the catalog key at once")
	}
	if ttl, _ := osexec.Command("redis-cli", "-n", "15", "ttl", "kujie:v1:catalog").Output(); strings.TrimSpace(string(ttl)) == "-1" {
		t.Fatal("catalog key has no TTL")
	}
}

func TestCacheDownRedisFallsBackToDatabase(t *testing.T) {
	app := orderApp0(t, "redis://127.0.0.1:1/0")
	if code, b := do(t, app, "GET", "/api/v1/customer/catalog", "", ""); code != 200 || !strings.Contains(b, `"menu_id":"m1"`) {
		t.Fatalf("catalog with dead redis = %d %s", code, b)
	}
}

func TestCacheSettingsSessionAndTableKeysFollowWrites(t *testing.T) {
	if out, err := osexec.Command("redis-cli", "-n", "15", "ping").Output(); err != nil || !strings.Contains(string(out), "PONG") {
		t.Skip("redis not running")
	}
	osexec.Command("redis-cli", "-n", "15", "flushdb").Run()
	app := orderApp0(t, "redis://127.0.0.1:6379/15")
	admin, _ := loginAsBoth(t, app)
	status := func() string { _, b := do(t, app, "GET", "/api/v1/customer/service-status", "", ""); return b }
	if !strings.Contains(status(), `"takeaway_fee_rp":2000`) || !strings.Contains(status(), `"ordering_open":true`) {
		t.Fatalf("initial status = %s", status())
	}
	if code, b := act1(t, app, admin, "settings.update_rounding", map[string]any{"cash_rounding_mode": "none", "rounding_multiple_rp": 0, "takeaway_fee_rp": 3500}); code != 200 {
		t.Fatalf("settings = %d %s", code, b)
	}
	if !strings.Contains(status(), `"takeaway_fee_rp":3500`) {
		t.Fatalf("settings key not refreshed: %s", status())
	}
	if code, b := act1(t, app, admin, "session.stop_orders", map[string]any{"session_id": "s1", "expected_version": 1}); code != 200 {
		t.Fatalf("stop = %d %s", code, b)
	}
	if !strings.Contains(status(), `"ordering_open":false`) {
		t.Fatalf("session key not refreshed: %s", status())
	}
	exec(t, `insert into cafe_tables(id,name,qr_token_hash,version) values ('T9','T9',sha256('TOK9'::bytea),1)`)
	ctx := func(tok string) int {
		c, _ := do(t, app, "GET", "/api/v1/customer/table-contexts/"+tok, "", "")
		return c
	}
	if ctx("TOK9") != 200 || ctx("TOK9") != 200 {
		t.Fatal("table context must resolve")
	}
	if code, b := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "T9", "active": false, "expected_version": 1}); code != 200 {
		t.Fatalf("table off = %d %s", code, b)
	}
	if ctx("TOK9") == 200 {
		t.Fatal("deactivated table still served from cache")
	}
}
