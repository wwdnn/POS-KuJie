package postgres

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/application"
)

// NewServices wires every repository onto one pool and one transaction runner.
// Keeping the assembly here means the HTTP layer never names a repository or a
// pool, and swapping storage stays a one-file change.
func NewServices(pool *pgxpool.Pool, media application.MediaFiles) *application.Services {
	transactions := NewTransactionRunner(pool)
	actions := NewActionRepository(transactions)
	return &application.Services{
		Auth:               application.NewAuthService(transactions, NewAuthRepository(transactions)),
		Action:             application.NewActionService(transactions, actions),
		Branding:           application.NewBrandingService(transactions, NewBrandingRepository(transactions), actions),
		Cash:               application.NewCashService(transactions, NewCashRepository(transactions)),
		CashSale:           application.NewCashSaleService(transactions, NewCashSaleRepository(transactions)),
		Catalog:            application.NewCatalogQuery(NewCatalogRepository(pool)),
		CatalogAdmin:       application.NewCatalogAdminService(transactions, NewCatalogAdminRepository(transactions)),
		Correction:         application.NewCorrectionService(transactions, NewCorrectionRepository(transactions)),
		CustomerSession:    application.NewCustomerSessionService(transactions, NewCustomerSessionRepository(transactions)),
		Dispatch:           application.NewDispatchService(transactions, NewDispatchRepository(transactions)),
		Media:              application.NewMediaService(transactions, NewMediaRepository(transactions), media),
		UserAdmin:          application.NewUserAdminService(transactions, NewUserAdminRepository(transactions)),
		Print:              application.NewPrintService(transactions, NewPrintRepository(transactions)),
		Fulfillment:        application.NewFulfillmentService(transactions, NewFulfillmentRepository(transactions)),
		OperationalSession: application.NewOperationalSessionService(transactions, NewOperationalSessionRepository(transactions)),
		Outbox:             application.NewOutboxService(transactions, NewOutboxRepository(transactions)),
		Order:              application.NewOrderService(transactions, NewOrderRepository(transactions)),
		Payment:            application.NewPaymentService(transactions, NewPaymentRepository(transactions)),
		Query:              application.NewQueryService(transactions, NewQueryRepository(transactions)),
		Quarantine:         application.NewQuarantineService(transactions, NewQuarantineRepository(transactions)),
		Reserve:            application.NewReserveService(transactions, NewReserveRepository(transactions)),
		Refund:             application.NewRefundService(transactions, NewRefundRepository(transactions)),
		Settings:           application.NewSettingsService(transactions, NewSettingsRepository(transactions)),
		Sync:               application.NewSyncService(transactions, NewSyncRepository(transactions)),
	}
}
