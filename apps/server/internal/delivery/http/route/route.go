package route

import (
	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/delivery/http"
)

// RouteConfig lists every controller and guard. Feature tasks append fields and
// register their routes in Setup. Guards are applied per route, so unknown
// paths stay 404 instead of turning into 401.
type RouteConfig struct {
	App                          *fiber.App
	AuthController               *http.AuthController
	UserAdminController          *http.UserAdminController
	CustomerSessionController    *http.CustomerSessionController
	OperationalSessionController *http.OperationalSessionController
	ActionController             *http.ActionController
	SyncController               *http.SyncController
	ReserveController            *http.ReserveController
	CatalogController            *http.CatalogController
	BrandingController           *http.BrandingController
	MediaController              *http.MediaController
	OrderController              *http.OrderController
	PaymentController            *http.PaymentController
	CashController               *http.CashController
	RefundController             *http.RefundController
	CorrectionController         *http.CorrectionController
	PrintController              *http.PrintController
	QuarantineController         *http.QuarantineController
	EventController              *http.EventController
	SessionReportController      *http.SessionReportController
	OperationsController         *http.OperationsController

	StaffAuth    fiber.Handler // bearer token; sets the actor
	AdminOnly    fiber.Handler // after StaffAuth: 403 unless admin
	CustomerAuth fiber.Handler // customer cookie + CSRF on mutations
	// RequireAdmin builds an admin gate with a route specific 403 message.
	RequireAdmin func(detail string) fiber.Handler
}

func (c *RouteConfig) Setup() {
	c.App.Get("/readyz", c.OperationsController.Ready)
	c.SetupGuestRoute()
	c.SetupStaffRoute()
	c.SetupAdminRoute()
	c.SetupCustomerRoute()
}

func (c *RouteConfig) SetupGuestRoute() {
	c.App.Post("/api/v1/staff/auth/login", c.AuthController.Login)
	c.App.Post("/api/v1/customer/sessions", c.CustomerSessionController.Create)
	c.App.Get("/api/v1/customer/catalog", c.CatalogController.Catalog)
	c.App.Get("/api/v1/customer/table-contexts/:token", c.CatalogController.TableContext)
	c.App.Get("/api/v1/customer/service-status", c.CatalogController.ServiceStatus)
	c.App.Get("/api/v1/customer/qris-image", c.MediaController.QRISImage)
	c.App.Get("/media/:id/:file", c.MediaController.Serve)
}

func (c *RouteConfig) SetupStaffRoute() {
	c.App.Post("/api/v1/staff/auth/logout", c.StaffAuth, c.AuthController.Logout)
	c.App.Get("/api/v1/staff/me", c.StaffAuth, c.AuthController.Me)
	c.App.Get("/api/v1/staff/operational-sessions/current", c.StaffAuth, c.OperationalSessionController.Current)
	c.App.Get("/api/v1/staff/operational-sessions", c.StaffAuth, c.OperationalSessionController.History)
	c.App.Post("/api/v1/staff/actions", c.StaffAuth, c.ActionController.Execute)
	c.App.Get("/api/v1/sync/changes", c.StaffAuth, c.SyncController.Changes)
	c.App.Post("/api/v1/sync/push", c.StaffAuth, c.SyncController.Push)
	c.App.Get("/api/v1/staff/reserves", c.StaffAuth, c.ReserveController.List)
	c.App.Get("/api/v1/staff/tables", c.StaffAuth, c.CatalogController.Tables)
	c.App.Get("/api/v1/staff/settings", c.StaffAuth, c.BrandingController.GetSettings)
	c.App.Put("/api/v1/staff/settings", c.StaffAuth, c.RequireAdmin("Hanya admin dapat mengubah pengaturan."), c.BrandingController.PutSettings)
	c.App.Get("/api/v1/staff/settings/qris", c.StaffAuth, c.BrandingController.GetQRIS)
	c.App.Post("/api/v1/staff/settings/qris", c.StaffAuth, c.RequireAdmin("Hanya admin dapat mengganti gambar QRIS."), c.MediaController.PostQRIS)
	c.App.Get("/api/v1/staff/settings/receipt-template", c.StaffAuth, c.BrandingController.GetReceiptTemplate)
	c.App.Put("/api/v1/staff/settings/receipt-template", c.StaffAuth, c.RequireAdmin("Hanya admin dapat mengubah template struk."), c.BrandingController.PutReceiptTemplate)
	c.App.Get("/api/v1/staff/settings/tickets", c.StaffAuth, c.BrandingController.GetTickets)
	// SSE: no compress (Bootstrap limits it to the catalog), no buffering middleware.
	c.App.Get("/api/v1/staff/events", c.StaffAuth, c.EventController.Stream)
	c.App.Get("/api/v1/staff/history", c.StaffAuth, c.SessionReportController.History)
	c.App.Get("/api/v1/staff/orders", c.StaffAuth, c.OrderController.StaffList)
	c.App.Get("/api/v1/staff/orders/:id/progress", c.StaffAuth, c.OrderController.Progress)
	c.App.Get("/api/v1/staff/orders/:code", c.StaffAuth, c.OrderController.StaffByCode)
	c.App.Get("/api/v1/staff/paper-numbers/:code", c.StaffAuth, c.OrderController.PaperNumber)
	c.App.Get("/api/v1/staff/transactions", c.StaffAuth, c.OrderController.Transactions)
	c.App.Post("/api/v1/staff/orders/:id/verify-qris", c.StaffAuth, c.PaymentController.VerifyQRIS)
	c.App.Post("/api/v1/staff/orders/:id/late-payment", c.StaffAuth, c.RefundController.LatePayment)
	c.App.Post("/api/v1/staff/orders/:id/link-double-payment", c.StaffAuth, c.RefundController.LinkDoublePayment)
	c.App.Get("/api/v1/staff/orders/:id/refunds", c.StaffAuth, c.RefundController.ForOrder)
	c.App.Post("/api/v1/staff/refunds/:refund_id/complete", c.StaffAuth, c.RefundController.Complete)
	c.App.Post("/api/v1/staff/refunds/:refund_id/allocate", c.StaffAuth, c.RefundController.Allocate)
	c.App.Post("/api/v1/staff/orders/:id/mark-not-found", c.StaffAuth, c.CorrectionController.MarkNotFound)
	c.App.Post("/api/v1/staff/orders/:id/cancel-not-found", c.StaffAuth, c.CorrectionController.CancelNotFound)
	c.App.Post("/api/v1/staff/orders/:id/corrections", c.StaffAuth, c.RequireAdmin("Hanya admin dapat membuat koreksi."), c.CorrectionController.Add)
	c.App.Get("/api/v1/staff/orders/:id/corrections", c.StaffAuth, c.CorrectionController.List)
	c.App.Get("/api/v1/staff/orders/:id/print-jobs", c.StaffAuth, c.PrintController.ForOrder)
	c.App.Get("/api/v1/staff/sync/quarantine", c.StaffAuth, c.RequireAdmin("Hanya admin."), c.QuarantineController.List)
	c.App.Get("/api/v1/staff/cash-accounts", c.StaffAuth, c.CashController.Accounts)
	c.App.Get("/api/v1/staff/cash-movements", c.StaffAuth, c.CashController.Movements)
	c.App.Post("/api/v1/staff/cash-movements", c.StaffAuth, c.CashController.CreateMovement)
	c.App.Post("/api/v1/staff/cash-transfers", c.StaffAuth, c.CashController.CreateTransfer)
	c.App.Post("/api/v1/staff/cash-counts", c.StaffAuth, c.CashController.CreateCount)
	c.App.Get("/api/v1/staff/cash-recap", c.StaffAuth, c.CashController.Recap)
	c.App.Get("/api/v1/staff/operational-sessions/:session_id/closing-check", c.StaffAuth, c.CashController.ClosingCheck)
	c.App.Post("/api/v1/staff/operational-sessions/:session_id/close", c.StaffAuth, c.CashController.Close)
}

func (c *RouteConfig) SetupAdminRoute() {
	c.App.Get("/api/v1/admin/users", c.StaffAuth, c.AdminOnly, c.UserAdminController.List)
	c.App.Get("/api/v1/admin/catalog/categories", c.StaffAuth, c.AdminOnly, c.CatalogController.AdminCategories)
	c.App.Get("/api/v1/admin/catalog/work-groups", c.StaffAuth, c.AdminOnly, c.CatalogController.AdminWorkGroups)
	c.App.Get("/api/v1/admin/catalog/menu-items", c.StaffAuth, c.AdminOnly, c.CatalogController.AdminMenuItems)
	c.App.Get("/api/v1/admin/catalog/option-groups", c.StaffAuth, c.AdminOnly, c.CatalogController.AdminOptionGroups)
	c.App.Post("/api/v1/admin/sessions/:session_id/export", c.StaffAuth, c.RequireAdmin("Hanya admin dapat mengekspor sesi."), c.SessionReportController.Export)
	c.App.Post("/api/v1/admin/backups", c.StaffAuth, c.RequireAdmin("Hanya admin dapat menjalankan backup."), c.OperationsController.Backup)
	c.App.Get("/api/v1/admin/operations/status", c.StaffAuth, c.RequireAdmin("Hanya admin dapat melihat rincian operasi."), c.OperationsController.Status)
	c.App.Post("/api/v1/admin/media", c.StaffAuth, c.RequireAdmin("Hanya admin dapat mengunggah foto."), c.MediaController.Upload)
	c.App.Post("/api/v1/admin/users", c.StaffAuth, c.AdminOnly, c.UserAdminController.Create)
	c.App.Patch("/api/v1/admin/users/:user_id", c.StaffAuth, c.AdminOnly, c.UserAdminController.Update)
	c.App.Post("/api/v1/admin/users/:user_id/reset-password", c.StaffAuth, c.AdminOnly, c.UserAdminController.ResetPassword)
}

func (c *RouteConfig) SetupCustomerRoute() {
	c.App.Get("/api/v1/customer/csrf-token", c.CustomerAuth, c.CustomerSessionController.CSRFToken)
	c.App.Post("/api/v1/customer/orders", c.CustomerAuth, c.OrderController.Create)
	c.App.Get("/api/v1/customer/orders", c.CustomerAuth, c.OrderController.List)
	c.App.Get("/api/v1/customer/orders/:id", c.CustomerAuth, c.OrderController.Get)
	c.App.Get("/api/v1/customer/orders/:id/receipt", c.CustomerAuth, c.OrderController.Receipt)
	c.App.Post("/api/v1/customer/orders/:id/payment-claims", c.CustomerAuth, c.PaymentController.Claim)
	c.App.Get("/api/v1/customer/submissions/:id", c.CustomerAuth, c.OrderController.Submission)
}
