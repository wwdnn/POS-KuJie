package config

import (
	"context"
	"fmt"
	nethttp "net/http"
	"os"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"github.com/thekujie/server/internal/delivery/http"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/delivery/http/route"
	"github.com/thekujie/server/internal/delivery/job"
	"github.com/thekujie/server/internal/gateway/media"
	"github.com/thekujie/server/internal/gateway/sheets"
	"github.com/thekujie/server/internal/gateway/telegram"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"github.com/thekujie/server/internal/telemetry"
	"github.com/thekujie/server/internal/usecase"
	"gorm.io/gorm"
)

// Build is the release version, set at link time with
// -X github.com/thekujie/server/internal/config.Build=...; deploy smoke tests compare it.
var Build = "dev"

type BootstrapConfig struct {
	DB       *gorm.DB
	App      *fiber.App
	Log      *logrus.Logger
	Validate *validator.Validate
	Config   *viper.Viper
}

// Bootstrap is the single wiring point: repository -> usecase -> controller ->
// middleware -> routes. Feature tasks (T102+) append their wiring here.
func Bootstrap(c *BootstrapConfig) {
	c.App.Get("/healthz", func(ctx *fiber.Ctx) error {
		sqlDB, err := c.DB.DB()
		if err != nil || sqlDB.PingContext(ctx.UserContext()) != nil {
			return fiber.NewError(fiber.StatusServiceUnavailable, "database unavailable")
		}
		return ctx.JSON(fiber.Map{"status": "ok"})
	})
	c.App.Get("/version", func(ctx *fiber.Ctx) error {
		return ctx.JSON(fiber.Map{"api": "v1", "build": Build})
	})

	// repositories
	authRepository := repository.NewAuthRepository()
	userAdminRepository := repository.NewUserAdminRepository()
	customerSessionRepository := repository.NewCustomerSessionRepository()
	operationalSessionRepository := repository.NewOperationalSessionRepository()
	actionRepository := repository.NewActionRepository()
	syncRepository := repository.NewSyncRepository()
	catalogRepository := repository.NewCatalogRepository()
	catalogAdminRepository := repository.NewCatalogAdminRepository()
	brandingRepository := repository.NewBrandingRepository()
	settingsRepository := repository.NewSettingsRepository()
	mediaRepository := repository.NewMediaRepository()
	orderRepository := repository.NewOrderRepository()
	orderQueryRepository := repository.NewOrderQueryRepository()
	paymentRepository := repository.NewPaymentRepository()
	reserveRepository := repository.NewReserveRepository(paymentRepository, orderQueryRepository)
	refundRepository := repository.NewRefundRepository()
	cashRepository := repository.NewCashRepository()
	cashSaleRepository := repository.NewCashSaleRepository()
	workRepository := repository.NewWorkRepository(orderRepository, paymentRepository)
	mediaFiles := media.New(c.Config.GetString("media.dir"))

	// use cases
	authUseCase := usecase.NewAuthUseCase(c.DB, c.Log, c.Validate, authRepository)
	userAdminUseCase := usecase.NewUserAdminUseCase(c.DB, c.Log, c.Validate, userAdminRepository, authRepository)
	customerSessionUseCase := usecase.NewCustomerSessionUseCase(c.DB, c.Log, c.Validate, customerSessionRepository)
	operationalSessionUseCase := usecase.NewOperationalSessionUseCase(c.DB, c.Log, c.Validate, operationalSessionRepository)
	actionUseCase := usecase.NewActionUseCase(c.DB, c.Log, c.Validate, actionRepository)
	catalogUseCase := usecase.NewCatalogUseCase(c.DB, c.Log, c.Validate, catalogRepository)
	catalogAdminUseCase := usecase.NewCatalogAdminUseCase(catalogAdminRepository)
	settingsUseCase := usecase.NewSettingsUseCase(c.DB, c.Log, c.Validate, settingsRepository)
	brandingUseCase := usecase.NewBrandingUseCase(c.DB, c.Log, c.Validate, brandingRepository, mediaRepository, actionRepository, loadEnvQRIS())
	orderQueryUseCase := usecase.NewOrderQueryUseCase(c.DB, c.Log, c.Validate, orderQueryRepository, brandingUseCase)
	orderUseCase := usecase.NewOrderUseCase(c.DB, c.Log, c.Validate, orderRepository, orderQueryUseCase)
	cashUseCase := usecase.NewCashUseCase(cashRepository).Attach(c.DB, c.Log, operationalSessionUseCase)
	refundUseCase := usecase.NewRefundUseCase(refundRepository).Attach(c.DB, c.Log, paymentRepository, cashUseCase, operationalSessionUseCase)
	paymentUseCase := usecase.NewPaymentUseCase(c.DB, c.Log, c.Validate, paymentRepository, refundUseCase, orderQueryUseCase)
	reserveUseCase := usecase.NewReserveUseCase(c.DB, reserveRepository)
	cashSaleUseCase := usecase.NewCashSaleUseCase(orderRepository, paymentRepository, cashSaleRepository, settingsRepository, cashUseCase)
	workUseCase := usecase.NewWorkUseCase(workRepository)
	correctionUseCase := usecase.NewCorrectionUseCase(c.DB, c.Log, repository.NewCorrectionRepository(orderRepository), paymentRepository, refundUseCase)
	printUseCase := usecase.NewPrintUseCase(c.DB, c.Log, repository.NewPrintRepository())
	quarantineUseCase := usecase.NewQuarantineUseCase(c.DB, c.Log, repository.NewQuarantineRepository())
	syncUseCase := usecase.NewSyncUseCase(c.DB, actionUseCase, syncRepository)
	sessionReportUseCase := usecase.NewSessionReportUseCase(c.DB, c.Log, c.Validate, repository.NewSessionReportRepository(), cashRepository)
	OutboxUseCase = usecase.NewOutboxUseCase(c.DB, c.Log, c.Validate, repository.NewOutboxRepository())
	sheetsGateway := sheets.New(c.Config.GetString("integrations.sheets_url"))
	telegramGateway := telegram.New(c.Config.GetString("integrations.telegram_url"), c.Config.GetString("integrations.telegram_chat_id"))
	StatsUseCase = usecase.NewStatsUseCase(c.DB, repository.NewStatsRepository())
	MediaUseCase = usecase.NewMediaUseCase(c.DB, c.Log, c.Validate, mediaFiles, mediaRepository)

	operationsUseCase := usecase.NewOperationsUseCase(c.DB, c.Log, MediaUseCase, sheetsGateway, telegramGateway)

	// controllers
	authController := http.NewAuthController(authUseCase, c.Log)
	userAdminController := http.NewUserAdminController(userAdminUseCase, c.Log)
	customerSessionController := http.NewCustomerSessionController(customerSessionUseCase, c.Log)
	operationalSessionController := http.NewOperationalSessionController(operationalSessionUseCase, c.Log)

	base := publicBase(c.Config)
	actionController := http.NewActionController(actionUseCase, base, c.Log)
	http.RegisterCatalogActions(actionController, catalogAdminUseCase, brandingUseCase, settingsUseCase)
	http.RegisterWorkActions(actionController, workUseCase)
	http.RegisterCashActions(actionController, cashUseCase)
	http.RegisterPrintActions(actionController, printUseCase, os.Getenv("PRINT_AUDIT_ENABLED") == "false")
	http.RegisterQuarantineActions(actionController, quarantineUseCase)
	http.RegisterSessionActions(actionController, operationalSessionUseCase)
	http.RegisterReserveActions(actionController, reserveUseCase, paymentUseCase)
	http.RegisterSaleActions(actionController, cashSaleUseCase, os.Getenv("POS_QRIS_ENABLED") == "false")

	// Photos upload up to 2 MiB, the JSON API stays at 1 MiB (tech-spec 7.1).
	c.App.Use(func(ctx *fiber.Ctx) error {
		if len(ctx.Body()) > 1<<20 && ctx.Path() != "/api/v1/admin/media" && ctx.Path() != "/api/v1/staff/settings/qris" {
			return fiber.ErrRequestEntityTooLarge
		}
		return ctx.Next()
	})
	// Only the guest catalog is large JSON; other paths (SSE) must never be buffered.
	c.App.Use(compress.New(compress.Config{Next: func(ctx *fiber.Ctx) bool {
		return ctx.Path() != "/api/v1/customer/catalog" || !strings.Contains(ctx.Get(fiber.HeaderAcceptEncoding), "gzip")
	}}))

	routeConfig := route.RouteConfig{
		ActionController:             actionController,
		SyncController:               http.NewSyncController(syncUseCase, actionController, quarantineUseCase, os.Getenv("PRINT_AUDIT_ENABLED") == "false"),
		ReserveController:            http.NewReserveController(reserveUseCase),
		CatalogController:            http.NewCatalogController(catalogUseCase, operationalSessionUseCase, settingsUseCase, base, c.Log),
		BrandingController:           http.NewBrandingController(brandingUseCase, settingsUseCase),
		MediaController:              http.NewMediaController(MediaUseCase, brandingUseCase, c.Log),
		OrderController:              http.NewOrderController(orderUseCase, orderQueryUseCase, c.Log),
		PaymentController:            http.NewPaymentController(paymentUseCase, c.Log),
		CashController:               http.NewCashController(cashUseCase, operationalSessionUseCase, orderQueryUseCase, c.Log),
		RefundController:             http.NewRefundController(refundUseCase, c.Log),
		CorrectionController:         http.NewCorrectionController(correctionUseCase),
		PrintController:              http.NewPrintController(printUseCase),
		QuarantineController:         http.NewQuarantineController(quarantineUseCase),
		EventController:              http.NewEventController(syncUseCase),
		SessionReportController:      http.NewSessionReportController(sessionReportUseCase),
		OperationsController:         http.NewOperationsController(operationsUseCase),
		RequireAdmin:                 func(detail string) fiber.Handler { return middleware.RequireRole(detail, "admin") },
		App:                          c.App,
		AuthController:               authController,
		UserAdminController:          userAdminController,
		CustomerSessionController:    customerSessionController,
		OperationalSessionController: operationalSessionController,
		StaffAuth:                    middleware.NewStaffAuth(authUseCase, c.Log),
		AdminOnly:                    middleware.NewAdminOnly(),
		CustomerAuth:                 middleware.NewCustomerAuth(customerSessionUseCase),
	}
	routeConfig.Setup()
}

// StatsUseCase is exported so cmd/web can feed the Prometheus gauges.
var StatsUseCase *usecase.StatsUseCase

// OutboxUseCase is exported so cmd/web (alerts) and cmd/worker can queue and lease jobs.
var OutboxUseCase *usecase.OutboxUseCase

// MediaUseCase is exported so cmd/web can run the hourly collector.
var MediaUseCase *usecase.MediaUseCase

// publicBase is the origin guests open. PUBLIC_BASE_URL wins: a QR is printed and must not
// depend on the Host header. Unset in production -> "" (qr_url null); in development ->
// request origin (https only when this connection is TLS; ctx.Protocol/Hostname trust X-Forwarded-* by default, so they are not used).
func publicBase(v *viper.Viper) func(*fiber.Ctx) string {
	fixed, _ := ParsePublicBase(v.GetString("web.public_base_url"))
	prod := v.GetString("app.env") == "production"
	return func(ctx *fiber.Ctx) string {
		if fixed != "" || prod {
			return fixed
		}
		scheme := "http"
		if ctx.Context().IsTLS() {
			scheme = "https"
		}
		base, err := ParsePublicBase(scheme + "://" + string(ctx.Context().Host()))
		if err != nil {
			return ""
		}
		return base
	}
}

// loadEnvQRIS reads the static QRIS fallback once; nil when unset or unreadable, so the
// payment page says "ask the cashier" instead of a wrong or missing code.
func loadEnvQRIS() *model.EnvQRIS {
	merchant, file := os.Getenv("QRIS_MERCHANT_NAME"), os.Getenv("QRIS_IMAGE_FILE")
	if merchant == "" || file == "" {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil || len(data) == 0 {
		return nil
	}
	return &model.EnvQRIS{Merchant: merchant, Image: data, Mime: nethttp.DetectContentType(data)}
}

// Metrics records request metrics by route pattern and serves them on loopback.
func Metrics(app *fiber.App, port int, log *logrus.Logger) (shutdown func()) {
	tm := telemetry.New()
	// Gauges read at scrape time; Bootstrap runs after Metrics, so StatsUseCase is looked up lazily.
	tm.WatchStats(func() (telemetry.Stats, error) {
		if StatsUseCase == nil {
			return telemetry.Stats{}, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return StatsUseCase.Read(ctx)
	})
	app.Use(func(ctx *fiber.Ctx) error {
		start := time.Now()
		err := ctx.Next()
		route := "unmatched"
		if r := ctx.Route(); r != nil && r.Path != "" && r.Path != "/" {
			route = r.Path
		}
		status := ctx.Response().StatusCode()
		if err != nil {
			if fe, ok := err.(*fiber.Error); ok {
				status = fe.Code
			} else if p, ok := err.(*model.Problem); ok {
				status = p.Status
			} else {
				status = 500
			}
		}
		// Clone: fasthttp reuses these buffers, and the label outlives the request.
		tm.Observe(strings.Clone(ctx.Method()), strings.Clone(route), status, time.Since(start))
		return err
	})
	srv := &nethttp.Server{Addr: fmt.Sprintf("127.0.0.1:%d", port), Handler: tm.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != nethttp.ErrServerClosed {
			log.Errorf("metrics server failed: %v", err)
		}
	}()
	return func() { _ = srv.Close() }
}

// NewOutboxWorker wires the outbox worker (cmd/worker): it owns delivery to Sheets and Telegram,
// retry and backoff, so the web process never waits on either.
func NewOutboxWorker(db *gorm.DB, log *logrus.Logger, validate *validator.Validate, v *viper.Viper) *job.OutboxWorker {
	host, _ := os.Hostname()
	concurrency := v.GetInt("worker.concurrency")
	if concurrency < 1 {
		concurrency = 4
	}
	return &job.OutboxWorker{
		UseCase:     usecase.NewOutboxUseCase(db, log, validate, repository.NewOutboxRepository()),
		Sheets:      sheets.New(v.GetString("integrations.sheets_url")),
		Telegram:    telegram.New(v.GetString("integrations.telegram_url"), v.GetString("integrations.telegram_chat_id")),
		Log:         log,
		ID:          fmt.Sprintf("%s-%d", host, os.Getpid()),
		Concurrency: concurrency,
		Lease:       2 * time.Minute,
		Interval:    2 * time.Second,
		Now:         time.Now,
	}
}
