package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var pngHeader = []byte("\x89PNG\r\n\x1a\n-qris")

func TestCustomerPaymentInstructionsFromConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "qris.png")
	if err := os.WriteFile(file, pngHeader, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QRIS_MERCHANT_NAME", "The Kujie")
	t.Setenv("QRIS_IMAGE_FILE", file)
	h, _, _ := qaFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "pay-1", guestBasket("pay-1", price, item, 1))
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Data struct {
			Total int64 `json:"total_due_rp"`
			Pay   struct {
				Merchant string `json:"merchant_name"`
				URL      string `json:"qr_url"`
			} `json:"payment_instructions"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if out.Data.Pay.Merchant != "The Kujie" || out.Data.Pay.URL != qrisImagePath || out.Data.Total != price {
		t.Fatalf("payload: %s", w.Body.String())
	}
	img := guestCall(h, "GET", qrisImagePath, cookie, "", "")
	if img.Code != 200 || img.Header().Get("Content-Type") != "image/png" || img.Body.String() != string(pngHeader) {
		t.Fatalf("image: %d %q", img.Code, img.Header().Get("Content-Type"))
	}
	// detail and submission lookup carry the same instructions
	for _, path := range []string{"/api/v1/customer/orders/pay-1", "/api/v1/customer/submissions/pay-1"} {
		if r := guestCall(h, "GET", path, cookie, "", ""); !strings.Contains(r.Body.String(), `"merchant_name":"The Kujie"`) {
			t.Fatalf("%s lacks instructions: %s", path, r.Body.String())
		}
	}
}

// Regression: the read path once skipped checkout_*, so the list and detail
// showed a zero deadline and the web treated every unpaid order as expired.
func TestCustomerReadsCarryCheckoutDeadline(t *testing.T) {
	h, _, _ := qaFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "dl-1", guestBasket("dl-1", price, item, 1)); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	for _, path := range []string{"/api/v1/customer/orders", "/api/v1/customer/orders/dl-1"} {
		body := guestCall(h, "GET", path, cookie, "", "").Body.String()
		if strings.Contains(body, `"deadline_at":"0001-`) || !strings.Contains(body, `"deadline_at":"20`) {
			t.Fatalf("%s zero deadline: %s", path, body)
		}
	}
}

func TestCustomerPaymentWithoutQRISConfigIsExplicit(t *testing.T) {
	t.Setenv("QRIS_MERCHANT_NAME", "")
	t.Setenv("QRIS_IMAGE_FILE", "")
	h, _, _ := qaFixture(t)
	if w := guestCall(h, "GET", qrisImagePath, "", "", ""); w.Code != 404 {
		t.Fatalf("image without config: %d", w.Code)
	}
	if loadQRIS("x", filepath.Join(t.TempDir(), "missing.png")) != nil {
		t.Fatal("missing file must disable QRIS, not show a broken code")
	}
}
