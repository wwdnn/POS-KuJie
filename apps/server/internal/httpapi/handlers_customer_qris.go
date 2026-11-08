package httpapi

import (
	"net/http"
	"os"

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

func (a *API) instructions() *paymentInstructions {
	if a.qris == nil {
		return nil
	}
	return &paymentInstructions{MerchantName: a.qris.merchant, QRURL: qrisImagePath}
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
	if c.qris == nil {
		problem(w, 404, "NOT_FOUND", "QRIS belum tersedia", "Hubungi kasir untuk pembayaran.")
		return
	}
	w.Header().Set("Content-Type", c.qris.mime)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(c.qris.image)
}
