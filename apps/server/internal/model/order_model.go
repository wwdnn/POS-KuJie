package model

import (
	"net/http"
	"time"

	"github.com/thekujie/server/internal/entity"
)

// CreateOrderRequest is the guest basket. ItemID is ignored: the server assigns line ids.
type CreateOrderRequest struct {
	OrderID         string `json:"order_id"`
	ServiceType     string `json:"service_type"`
	AcceptedTotalRp int64  `json:"accepted_total_rp"`
	Items           []struct {
		ItemID    string   `json:"item_id"`
		MenuID    string   `json:"menu_id"`
		Quantity  int      `json:"quantity"`
		OptionIDs []string `json:"option_ids"`
		Notes     string   `json:"notes"`
	} `json:"items"`

	// Set by the controller, never decoded.
	IdempotencyKey    string    `json:"-"`
	CustomerSessionID string    `json:"-"`
	Now               time.Time `json:"-"`
}

// RemovedItem is a reserve line the kitchen declared unavailable (FR20).
type RemovedItem struct {
	ID           string `json:"id"`
	NameSnapshot string `json:"name_snapshot"`
	Quantity     int    `json:"quantity"`
}

// RefundSummary tells the guest what they are owed without exposing staff notes.
type RefundSummary struct {
	Status    string `json:"status"` // none | pending | done
	TotalRp   int64  `json:"total_rp"`
	PaidRp    int64  `json:"paid_rp"`
	PendingRp int64  `json:"pending_rp"`
}

// PaymentInstructions ride on the order so the QR and the amount come from one response.
type PaymentInstructions struct {
	MerchantName string `json:"merchant_name"`
	QRURL        string `json:"qr_url"`
}

// CustomerOrderResponse is the order as the guest sees it. Same body for 201, replay and GET.
type CustomerOrderResponse struct {
	*entity.OrderView
	Fulfillment []entity.WorkProgress `json:"fulfillment"`
	Refund      RefundSummary         `json:"refund"`
	Receipt     struct {
		Available bool   `json:"available"`
		URL       string `json:"url,omitempty"`
	} `json:"receipt"`
	RemovedItems []RemovedItem        `json:"removed_items"`
	Instructions *PaymentInstructions `json:"payment_instructions"`
}

// CreateOrderResult carries the replay flag the controller turns into 200 vs 201.
type CreateOrderResult struct {
	Order    *CustomerOrderResponse
	Replayed bool
}

// SubmissionResponse answers "did my order go through?" (found).
type SubmissionResponse struct {
	State string                 `json:"state"`
	Order *CustomerOrderResponse `json:"order,omitempty"`
}

// ReceiptResponse is the proof of a verified payment.
type ReceiptResponse struct {
	Order    *entity.OrderView    `json:"order"`
	Payments []entity.PaymentView `json:"payments"`
}

// StaffOrderResponse is the counter lookup: the order plus removed_items, always an array.
type StaffOrderResponse struct {
	*entity.OrderView
	RemovedItems []RemovedItem `json:"removed_items"`
}

// TransactionRow is one line of the staff Riwayat list.
type TransactionRow struct {
	OrderID         string    `json:"order_id"`
	Code            string    `json:"order_code"`
	Table           string    `json:"table_name"`
	CustomerLabel   string    `json:"customer_label"`
	QueueNumber     int64     `json:"queue_number"`
	ServiceType     string    `json:"service_type"`
	Status          string    `json:"order_status"`
	Method          string    `json:"method"`
	TotalRp         int64     `json:"total_rp"`
	RefundPendingRp int64     `json:"refund_pending_rp"`
	RefundDoneRp    int64     `json:"refund_done_rp"`
	CreatedAt       time.Time `json:"created_at"`
}

// TransactionFilter: Search matches code, table name, customer label or A-nn; RefundPending keeps orders owing money back.
type TransactionFilter struct {
	Search        string
	RefundPending bool
}

func ProblemIdempotencyConflict() *Problem {
	return NewProblem(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Kunci sudah dipakai", "Kunci ini sudah dipakai untuk pesanan yang berbeda.")
}

func ProblemOrderingClosed() *Problem {
	return NewProblem(http.StatusConflict, "ORDERING_CLOSED", "Pemesanan tutup", "Saat ini kafe tidak menerima pesanan baru.")
}

func ProblemRepriceRequired() *Problem {
	return NewProblem(http.StatusConflict, "REPRICE_REQUIRED", "Total berubah", "Harga atau ketersediaan menu berubah. Tinjau ulang pesanan Anda.")
}

func ProblemActiveUnpaidOrder() *Problem {
	return NewProblem(http.StatusConflict, "ACTIVE_UNPAID_ORDER", "Masih ada pesanan belum lunas", "Selesaikan pesanan sebelumnya sebelum memesan lagi.")
}

func ProblemOrderNotFound() *Problem {
	return NewProblem(http.StatusNotFound, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia untuk sesi ini.")
}

func ProblemStaffOrderNotFound() *Problem {
	return NewProblem(http.StatusNotFound, "NOT_FOUND", "Pesanan tidak ditemukan", "Kode pesanan tidak dikenal.")
}

func ProblemReceiptUnavailable() *Problem {
	return NewProblem(http.StatusConflict, "RECEIPT_UNAVAILABLE", "Struk belum tersedia", "Struk tersedia setelah pembayaran terverifikasi.")
}

// ProblemItemUnavailable pins the missing menu line (items[i].menu_id).
func ProblemItemUnavailable(field string) *Problem {
	const detail = "Ada menu yang sudah habis atau tidak aktif."
	p := NewProblem(http.StatusNotFound, "NOT_FOUND", "Menu tidak tersedia", detail)
	p.Errors = []FieldError{{Field: field, Code: "ITEM_UNAVAILABLE", Message: detail}}
	return p
}

// ProblemOrderInvalid is INVALID_INPUT with one errors[] entry; field and code are optional.
func ProblemOrderInvalid(field, code, detail string) *Problem {
	if code == "" {
		code = "ORDER_INVALID"
	}
	p := NewProblem(http.StatusBadRequest, "INVALID_INPUT", "Data tidak valid", detail)
	p.Errors = []FieldError{{Field: field, Code: code, Message: detail}}
	return p
}

func ProblemOrderFormat() *Problem {
	return ProblemInvalidInput("Format pesanan tidak sah.")
}

func ProblemIdempotencyKey() *Problem {
	return ProblemInvalidInput("Header Idempotency-Key wajib ada dan harus sama dengan order_id.")
}
