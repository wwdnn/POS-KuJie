package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

type BrandingUseCase struct {
	DB               *gorm.DB
	Log              *logrus.Logger
	Validate         *validator.Validate
	BrandingRepo     *repository.BrandingRepository
	MediaRepository  *repository.MediaRepository
	ActionRepository *repository.ActionRepository
	Env              *model.EnvQRIS // static fallback while nothing is saved; nil = none
}

func NewBrandingUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate, b *repository.BrandingRepository, m *repository.MediaRepository, a *repository.ActionRepository, env *model.EnvQRIS) *BrandingUseCase {
	return &BrandingUseCase{DB: db, Log: logger, Validate: validate, BrandingRepo: b, MediaRepository: m, ActionRepository: a, Env: env}
}

func (c *BrandingUseCase) internal(err error, detail string) error {
	c.Log.WithError(err).Error(detail)
	return model.ProblemInternal("Kesalahan server", detail)
}

// QRISView: db setting first, env file only while nothing is saved.
func (c *BrandingUseCase) QRISView(ctx context.Context) (model.QRISView, error) {
	s, err := c.BrandingRepo.ReadQRIS(c.DB.WithContext(ctx))
	if err != nil {
		return model.QRISView{}, c.internal(err, "Pengaturan QRIS tidak dapat dibaca.")
	}
	img := model.QRISImagePath
	switch {
	case s != nil:
		return model.QRISView{Configured: true, Source: "db", MerchantName: s.MerchantName, ImageURL: &img, MediaID: &s.MediaID, Revision: s.Revision, UpdatedBy: &s.UpdatedBy, UpdatedAt: &s.UpdatedAt}, nil
	case c.Env != nil:
		return model.QRISView{Configured: true, Source: "env", MerchantName: c.Env.Merchant, ImageURL: &img}, nil
	}
	return model.QRISView{Source: "none"}, nil
}

// ActiveQRIS: merchant, media id ("" = env file); ok=false when none.
func (c *BrandingUseCase) ActiveQRIS(ctx context.Context) (merchant, mediaID string, ok bool, err error) {
	s, err := c.BrandingRepo.ReadQRIS(c.DB.WithContext(ctx))
	switch {
	case err != nil:
		return "", "", false, c.internal(err, "QRIS tidak dapat dibaca.")
	case s != nil:
		return s.MerchantName, s.MediaID, true, nil
	case c.Env != nil:
		return c.Env.Merchant, "", true, nil
	}
	return "", "", false, nil
}

func ValidMerchantName(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= model.MaxMerchantNameRunes && !hasControl(name, false)
}

func (c *BrandingUseCase) SetQRIS(ctx context.Context, mediaID, merchant, actorID, actorRole string) error {
	merchant = strings.TrimSpace(merchant)
	if !mediaIDPattern(mediaID) || !ValidMerchantName(merchant) {
		return model.ProblemInvalidMerchant()
	}
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	err := func() error {
		if err := c.ActionRepository.LockPublication(tx); err != nil {
			return err
		}
		if _, ok, err := c.MediaRepository.Bytes(tx, mediaID); err != nil {
			return err
		} else if !ok {
			return model.ErrMediaNotFound
		}
		saved, err := c.BrandingRepo.SaveQRIS(tx, mediaID, merchant, actorID)
		if err != nil {
			return err
		}
		return c.record(tx, "settings.set_qris", "qris", actorID, actorRole, saved)
	}()
	if err == nil {
		err = tx.Commit().Error
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, model.ErrMediaNotFound), errors.Is(err, repository.ErrInvalidReference):
		return model.ProblemMediaNotFound()
	}
	return c.internal(err, "QRIS tidak dapat disimpan.")
}

func (c *BrandingUseCase) ReceiptTemplate(ctx context.Context) (model.ReceiptTemplateView, error) {
	stored, at, by, err := c.BrandingRepo.ReadReceiptTemplate(c.DB.WithContext(ctx))
	if err != nil {
		return model.ReceiptTemplateView{}, c.internal(err, "Template struk tidak dapat dibaca.")
	}
	if stored == nil {
		return model.ReceiptTemplateView{ReceiptTemplate: model.DefaultReceiptTemplate()}, nil
	}
	stored.WithLogoURL()
	return model.ReceiptTemplateView{ReceiptTemplate: *stored, UpdatedBy: &by, UpdatedAt: &at}, nil
}

func (c *BrandingUseCase) SetReceiptTemplate(ctx context.Context, req *model.UpdateReceiptRequest) (model.ReceiptTemplateView, error) {
	if req.ExpectedRevision == nil || req.ShowLogo == nil || req.ShowTableOrName == nil || req.ShowQueue == nil || req.ShowCashier == nil {
		return model.ReceiptTemplateView{}, model.ProblemInvalidInput("Semua field template dan expected_revision wajib.")
	}
	t := model.ReceiptTemplate{
		ShowLogo: *req.ShowLogo, LogoMediaID: req.LogoMediaID, CafeName: strings.TrimSpace(req.CafeName),
		Address: strings.TrimSpace(req.Address), Footer: strings.TrimSpace(req.Footer),
		ShowTableOrName: *req.ShowTableOrName, ShowQueue: *req.ShowQueue, ShowCashier: *req.ShowCashier, PaperMM: req.PaperMM,
	}
	expected := *req.ExpectedRevision
	if !validReceipt(t, expected) {
		return model.ReceiptTemplateView{}, model.ProblemInvalidReceipt()
	}
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	err := func() error {
		if err := c.ActionRepository.LockPublication(tx); err != nil {
			return err
		}
		if t.LogoMediaID != "" {
			size, ok, err := c.MediaRepository.Bytes(tx, t.LogoMediaID)
			if err != nil {
				return err
			}
			if !ok || size > model.MaxReceiptLogoBytes {
				return model.ErrInvalidBranding
			}
		}
		saved, ok, err := c.BrandingRepo.SaveReceiptTemplate(tx, t, expected, req.ActorID)
		if err != nil {
			return err
		}
		if !ok {
			return model.ErrBrandingConflict
		}
		saved.WithLogoURL()
		t = saved
		return c.record(tx, "settings.update_receipt_template", "receipt_template", req.ActorID, req.ActorRole, saved)
	}()
	if err == nil {
		err = tx.Commit().Error
	}
	switch {
	case err == nil:
		return c.ReceiptTemplate(ctx)
	case errors.Is(err, model.ErrBrandingConflict):
		return model.ReceiptTemplateView{}, model.ProblemReceiptConflict()
	case errors.Is(err, model.ErrInvalidBranding), errors.Is(err, repository.ErrInvalidReference):
		return model.ReceiptTemplateView{}, model.ProblemInvalidReceipt()
	}
	return model.ReceiptTemplateView{}, c.internal(err, "Template tidak dapat disimpan.")
}

// record writes change_log (Android sync pull) and audit_log in the caller's transaction.
func (c *BrandingUseCase) record(tx *gorm.DB, op, entityID, actorID, actorRole string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	position, err := c.ActionRepository.SaveChange(tx, "settings", entityID, op, body)
	if err != nil {
		return err
	}
	meta, _ := json.Marshal(map[string]any{"change_position": position, "new": json.RawMessage(body)})
	return c.ActionRepository.SaveAudit(tx, actorID, actorRole, op, "settings", entityID, meta)
}

func (c *BrandingUseCase) TicketTemplates(ctx context.Context) ([]model.TicketTemplate, error) {
	out, err := c.BrandingRepo.TicketTemplates(c.DB.WithContext(ctx))
	if err != nil {
		return nil, c.internal(err, "Template tiket tidak dapat dibaca.")
	}
	return out, nil
}

// SetTicketTemplate runs inside the action envelope's transaction (publication already locked).
func (c *BrandingUseCase) SetTicketTemplate(tx *gorm.DB, groupID, title, footer string, expected int64, actorID string) (model.TicketTemplate, error) {
	title, footer = strings.TrimSpace(title), strings.TrimSpace(footer)
	if groupID == "" || expected < 0 || utf8.RuneCountInString(title) < 1 || utf8.RuneCountInString(title) > model.MaxTicketTitleRunes || hasControl(title, false) ||
		utf8.RuneCountInString(footer) > model.MaxTicketFooterRunes || hasControl(footer, true) {
		return model.TicketTemplate{}, model.ErrInvalidCatalog
	}
	revision, exists, err := c.BrandingRepo.LockTicketGroup(tx, groupID)
	if err != nil {
		return model.TicketTemplate{}, err
	}
	if !exists {
		return model.TicketTemplate{}, model.ErrInvalidCatalog
	}
	if revision != expected {
		return model.TicketTemplate{}, model.ErrVersionConflict
	}
	saved, err := c.BrandingRepo.SaveTicketTemplate(tx, model.TicketTemplate{GroupID: groupID, Title: title, Footer: footer, Revision: revision + 1}, actorID)
	if err != nil {
		return saved, err
	}
	body, err := json.Marshal(saved)
	if err != nil {
		return saved, err
	}
	_, err = c.ActionRepository.SaveChange(tx, "ticket_template", groupID, "ticket_template.upsert", body)
	return saved, err
}

func receiptLineLimit(paperMM int) int {
	if paperMM == 58 {
		return model.MaxReceipt58LineRunes
	}
	return model.MaxReceiptLineRunes
}

func validReceipt(t model.ReceiptTemplate, expected int64) bool {
	if expected < 0 || (t.PaperMM != 58 && t.PaperMM != 80) {
		return false
	}
	if n := utf8.RuneCountInString(t.CafeName); n < 1 || n > receiptLineLimit(t.PaperMM) || hasControl(t.CafeName, false) {
		return false
	}
	if hasControl(t.Address, true) || hasControl(t.Footer, true) || utf8.RuneCountInString(t.Footer) > model.MaxReceiptFooterRunes {
		return false
	}
	if t.Address != "" {
		rows := strings.Split(t.Address, "\n")
		if len(rows) > model.MaxReceiptAddressRows {
			return false
		}
		for _, row := range rows {
			if utf8.RuneCountInString(row) > receiptLineLimit(t.PaperMM) {
				return false
			}
		}
	}
	return !(t.ShowLogo && t.LogoMediaID == "" || t.LogoMediaID != "" && !mediaIDPattern(t.LogoMediaID))
}

func hasControl(s string, allowNewline bool) bool {
	for _, r := range s {
		// Cf (zero-width, bidi override) is invisible yet reorders or hides printed text.
		if unicode.IsControl(r) && !(allowNewline && r == '\n') || unicode.Is(unicode.Cf, r) {
			return true
		}
	}
	return false
}

func mediaIDPattern(id string) bool {
	if len(id) != 64 {
		return false
	}
	for _, ch := range id {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}
