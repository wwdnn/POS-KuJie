package httpapi

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

// qrisConfig is the cafe's static QRIS. The image is read once at startup:
// replacing it means replacing the file and restarting, which keeps the
// payment target out of any request path.
type qrisConfig struct {
	merchant string
	image    []byte
	mime     string
}

const qrisImagePath = "/api/v1/customer/qris-image"

// loadQRIS returns nil when unset or unreadable, so the payment page says
// "ask the cashier" instead of showing a wrong or missing code.
func loadQRIS(merchant, file string) *qrisConfig {
	if merchant == "" || file == "" {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil || len(data) == 0 {
		return nil
	}
	return &qrisConfig{merchant: merchant, image: data, mime: http.DetectContentType(data)}
}

type paymentInstructions struct {
	MerchantName string `json:"merchant_name"`
	QRURL        string `json:"qr_url"`
}

// instructions reads the active QRIS per request: one primary-key row (O(1)), no lock.
// Empty means "ask the cashier" (payment_instructions null).
func (a *API) instructions(ctx context.Context) *paymentInstructions {
	merchant, _, ok := a.activeQRIS(ctx)
	if !ok {
		return nil
	}
	return &paymentInstructions{MerchantName: merchant, QRURL: qrisImagePath}
}

// Payment instructions ride on the order so the QR and the amount always come from one response.
type orderWithPayment struct {
	*domain.Order
	Instructions *paymentInstructions `json:"payment_instructions"`
}
type customerViewWithPayment struct {
	application.CustomerOrderView
	Instructions *paymentInstructions `json:"payment_instructions"`
}

func (c *customerAPI) qrisImage(w http.ResponseWriter, r *http.Request) {
	_, mediaID, ok := c.activeQRIS(r.Context())
	if !ok {
		problem(w, 404, "NOT_FOUND", "QRIS belum tersedia", "Hubungi kasir untuk pembayaran.")
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	if mediaID == "" {
		h.Set("Content-Type", c.qris.mime)
		_, _ = w.Write(c.qris.image)
		return
	}
	f, err := c.services.Media.Open(mediaID, application.MediaCard)
	if err != nil {
		problem(w, 404, "NOT_FOUND", "QRIS belum tersedia", "Hubungi kasir untuk pembayaran.")
		return
	}
	defer f.Close()
	h.Set("Content-Type", "image/jpeg")
	h.Set("ETag", `"`+mediaID+`"`)
	http.ServeContent(w, r, "", time.Time{}, f)
}

// withPayment hides the QRIS while a reserve still waits for the kitchen (FR19):
// the guest is only asked to pay after confirmation.
func (a *API) withPayment(ctx context.Context, view application.CustomerOrderView) customerViewWithPayment {
	if view.Order != nil && view.Order.Status == domain.OrderAwaitingKitchen {
		return customerViewWithPayment{view, nil}
	}
	return customerViewWithPayment{view, a.instructions(ctx)}
}
