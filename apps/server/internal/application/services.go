package application

// Services is the single handle the HTTP layer holds. Handlers reach use cases
// through it instead of each one carrying its own dependency list, so adding a
// use case does not ripple through every handler constructor.
type Services struct {
	Auth               *AuthService
	Branding           *BrandingService
	Action             *ActionService
	Cash               *CashService
	CashSale           *CashSaleService
	Catalog            *CatalogQuery
	CatalogAdmin       *CatalogAdminService
	Correction         *CorrectionService
	CustomerSession    *CustomerSessionService
	Dispatch           *DispatchService
	Print              *PrintService
	UserAdmin          *UserAdminService
	Media              *MediaService
	Fulfillment        *FulfillmentService
	OperationalSession *OperationalSessionService
	Order              *OrderService
	Outbox             *OutboxService
	Payment            *PaymentService
	Query              *QueryService
	Reserve            *ReserveService
	Quarantine         *QuarantineService
	Refund             *RefundService
	Settings           *SettingsService
	Sync               *SyncService
}
