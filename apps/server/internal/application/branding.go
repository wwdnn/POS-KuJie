package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// FR123 (QRIS image) and FR124 (receipt template): admin-managed single-row settings.
var (
	ErrInvalidBranding = errors.New("invalid branding setting")
	// ErrBrandingConflict: expected_revision is stale.
	ErrBrandingConflict = errors.New("branding revision conflict")
)

const (
	MaxReceiptLineRunes   = 40 // 80 mm paper
	MaxReceipt58LineRunes = 32 // 58 mm paper
	MaxReceiptAddressRows = 4
	MaxReceiptFooterRunes = 200
	MaxReceiptLogoBytes   = 200 << 10
	MaxMerchantNameRunes  = 60
)

type QRISSetting struct {
	MediaID      string    `json:"media_id"`
	MerchantName string    `json:"merchant_name"`
	Revision     int64     `json:"revision"`
	UpdatedBy    string    `json:"updated_by"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ReceiptTemplate is the printable layout. Revision 0 = built-in default (no row).
type ReceiptTemplate struct {
	ShowLogo        bool   `json:"show_logo"`
	LogoMediaID     string `json:"logo_media_id"`
	LogoURL         string `json:"logo_url"`
	CafeName        string `json:"cafe_name"`
	Address         string `json:"address"`
	Footer          string `json:"footer"`
	ShowTableOrName bool   `json:"show_table_or_name"`
	ShowQueue       bool   `json:"show_queue"`
	ShowCashier     bool   `json:"show_cashier"`
	PaperMM         int    `json:"paper_mm"`
	Revision        int64  `json:"revision"`
}

// DefaultReceiptTemplate is returned while no admin has saved one.
func DefaultReceiptTemplate() ReceiptTemplate {
	return ReceiptTemplate{CafeName: "The Kujie", Footer: "Terima kasih", ShowTableOrName: true, ShowQueue: true, ShowCashier: true, PaperMM: 80}
}

func (t *ReceiptTemplate) withLogoURL() {
	t.LogoURL = ""
	if t.LogoMediaID != "" {
		t.LogoURL = MediaURL(t.LogoMediaID, MediaCard)
	}
}

// ReceiptConfigJSON is the validated payload stored in receipt_template.config (no logo, no revision).
func (t ReceiptTemplate) ReceiptConfigJSON() []byte {
	b, _ := json.Marshal(struct {
		ShowLogo        bool   `json:"show_logo"`
		CafeName        string `json:"cafe_name"`
		Address         string `json:"address"`
		Footer          string `json:"footer"`
		ShowTableOrName bool   `json:"show_table_or_name"`
		ShowQueue       bool   `json:"show_queue"`
		ShowCashier     bool   `json:"show_cashier"`
		PaperMM         int    `json:"paper_mm"`
	}{t.ShowLogo, t.CafeName, t.Address, t.Footer, t.ShowTableOrName, t.ShowQueue, t.ShowCashier, t.PaperMM})
	return b
}

type BrandingRepository interface {
	ReadQRIS(ctx context.Context) (*QRISSetting, error)
	SaveQRIS(ctx context.Context, mediaID, merchant, by string) (QRISSetting, error)
	ReadReceiptTemplate(ctx context.Context) (*ReceiptTemplate, time.Time, string, error)
	// MediaBytes returns the stored card size; ok=false when the media row is missing.
	MediaBytes(ctx context.Context, id string) (bytes int, ok bool, err error)
	// SaveReceiptTemplate writes only when the stored revision equals expected (0 = no row); false = conflict.
	SaveReceiptTemplate(ctx context.Context, t ReceiptTemplate, expected int64, by string) (ReceiptTemplate, bool, error)
	// TicketTemplates lists every work group with its ticket layout (title falls back to the group name).
	TicketTemplates(ctx context.Context) ([]TicketTemplate, error)
	// LockTicketGroup locks the group row; exists=false when the group is gone, revision 0 when it has no template row.
	LockTicketGroup(ctx context.Context, groupID string) (revision int64, exists bool, err error)
	SaveTicketTemplate(ctx context.Context, t TicketTemplate, by string) (TicketTemplate, error)
}

type BrandingService struct {
	transactions TransactionRunner
	repository   BrandingRepository
	actions      ActionRepository
}

func NewBrandingService(transactions TransactionRunner, repository BrandingRepository, actions ActionRepository) *BrandingService {
	return &BrandingService{transactions: transactions, repository: repository, actions: actions}
}

// QRIS reads the active setting: one primary-key row, no lock, O(1). nil = none saved.
func (s *BrandingService) QRIS(ctx context.Context) (result *QRISSetting, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.ReadQRIS(ctx)
		return err
	})
	return result, err
}

// SetQRIS points the setting at an already uploaded, validated media object. The old image becomes
// an orphan (kept for the retention period); orders already created keep nothing of it. O(1)+orphan sweep.
func (s *BrandingService) SetQRIS(ctx context.Context, mediaID, merchant, actorID, actorRole string) (result QRISSetting, err error) {
	merchant = strings.TrimSpace(merchant)
	if !mediaIDPattern(mediaID) || !ValidMerchantName(merchant) {
		return result, ErrInvalidBranding
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.actions.LockPublication(ctx); err != nil {
			return err
		}
		if _, ok, err := s.repository.MediaBytes(ctx, mediaID); err != nil {
			return err
		} else if !ok {
			return ErrMediaNotFound
		}
		if result, err = s.repository.SaveQRIS(ctx, mediaID, merchant, actorID); err != nil {
			return err
		}
		return s.record(ctx, "settings.set_qris", "qris", actorID, actorRole, result)
	})
	return result, err
}

// ValidMerchantName lets a handler reject a bad name before it stores an upload.
func ValidMerchantName(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= MaxMerchantNameRunes && !hasControl(name, false)
}

// receiptLineLimit is the column count of one printed line.
func receiptLineLimit(paperMM int) int {
	if paperMM == 58 {
		return MaxReceipt58LineRunes
	}
	return MaxReceiptLineRunes
}

// ReceiptTemplate reads the active template or the built-in default. O(1), no lock.
func (s *BrandingService) ReceiptTemplate(ctx context.Context) (t ReceiptTemplate, updatedAt time.Time, updatedBy string, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		stored, at, by, err := s.repository.ReadReceiptTemplate(ctx)
		if err != nil {
			return err
		}
		if stored == nil {
			t = DefaultReceiptTemplate()
			return nil
		}
		t, updatedAt, updatedBy = *stored, at, by
		t.withLogoURL()
		return nil
	})
	return t, updatedAt, updatedBy, err
}

func (s *BrandingService) SetReceiptTemplate(ctx context.Context, t ReceiptTemplate, expected int64, actorID, actorRole string) (result ReceiptTemplate, err error) {
	t.CafeName, t.Address, t.Footer = strings.TrimSpace(t.CafeName), strings.TrimSpace(t.Address), strings.TrimSpace(t.Footer)
	if err := validateReceipt(t, expected); err != nil {
		return result, err
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.actions.LockPublication(ctx); err != nil {
			return err
		}
		if t.LogoMediaID != "" {
			size, ok, err := s.repository.MediaBytes(ctx, t.LogoMediaID)
			if err != nil {
				return err
			}
			if !ok || size > MaxReceiptLogoBytes {
				return ErrInvalidBranding
			}
		}
		saved, ok, err := s.repository.SaveReceiptTemplate(ctx, t, expected, actorID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrBrandingConflict
		}
		saved.withLogoURL()
		result = saved
		return s.record(ctx, "settings.update_receipt_template", "receipt_template", actorID, actorRole, saved)
	})
	return result, err
}

// record writes change_log (so Android sync pull sees it) and audit_log in the caller's transaction.
func (s *BrandingService) record(ctx context.Context, op, entityID, actorID, actorRole string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	position, err := s.actions.SaveChange(ctx, Change{EntityType: "settings", EntityID: entityID, Operation: op, Payload: body})
	if err != nil {
		return err
	}
	meta, _ := json.Marshal(map[string]any{"change_position": position, "new": json.RawMessage(body)})
	return s.actions.SaveAudit(ctx, AuditEvent{ActorID: actorID, ActorRole: actorRole, Action: op, EntityType: "settings", EntityID: entityID, Metadata: meta})
}

func validateReceipt(t ReceiptTemplate, expected int64) error {
	if expected < 0 || (t.PaperMM != 58 && t.PaperMM != 80) {
		return ErrInvalidBranding
	}
	if n := utf8.RuneCountInString(t.CafeName); n < 1 || n > receiptLineLimit(t.PaperMM) || hasControl(t.CafeName, false) {
		return ErrInvalidBranding
	}
	if hasControl(t.Address, true) || hasControl(t.Footer, true) || utf8.RuneCountInString(t.Footer) > MaxReceiptFooterRunes {
		return ErrInvalidBranding
	}
	if t.Address != "" {
		rows := strings.Split(t.Address, "\n")
		if len(rows) > MaxReceiptAddressRows {
			return ErrInvalidBranding
		}
		for _, row := range rows {
			if utf8.RuneCountInString(row) > receiptLineLimit(t.PaperMM) {
				return ErrInvalidBranding
			}
		}
	}
	if t.ShowLogo && t.LogoMediaID == "" || t.LogoMediaID != "" && !mediaIDPattern(t.LogoMediaID) {
		return ErrInvalidBranding
	}
	return nil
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
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// TicketTemplate is the per work group kitchen/bar ticket layout. Revision 0 = group without a row.
type TicketTemplate struct {
	GroupID   string    `json:"group_id"`
	GroupName string    `json:"group_name,omitempty"`
	Title     string    `json:"title"`
	Footer    string    `json:"footer"`
	Revision  int64     `json:"revision"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

const (
	MaxTicketTitleRunes  = 40
	MaxTicketFooterRunes = 100
)

// TicketTemplates reads every group's ticket layout: one join, O(G) over tens of rows, no lock.
func (s *BrandingService) TicketTemplates(ctx context.Context) (result []TicketTemplate, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.TicketTemplates(ctx)
		return err
	})
	return result, err
}

// SetTicketTemplate edits one group's ticket title/footer under optimistic revision. Runs inside the
// action envelope's transaction (publication already locked); emits change_log ticket_template.upsert
// so cashier devices receive it. O(1): PK row lock + upsert.
func (s *BrandingService) SetTicketTemplate(ctx context.Context, groupID, title, footer string, expected int64, actorID string) (result TicketTemplate, err error) {
	title, footer = strings.TrimSpace(title), strings.TrimSpace(footer)
	if groupID == "" || expected < 0 || utf8.RuneCountInString(title) < 1 || utf8.RuneCountInString(title) > MaxTicketTitleRunes || hasControl(title, false) ||
		utf8.RuneCountInString(footer) > MaxTicketFooterRunes || hasControl(footer, true) {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		revision, exists, err := s.repository.LockTicketGroup(ctx, groupID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrInvalidCatalog
		}
		if revision != expected {
			return ErrVersionConflict
		}
		saved, err := s.repository.SaveTicketTemplate(ctx, TicketTemplate{GroupID: groupID, Title: title, Footer: footer, Revision: revision + 1}, actorID)
		if err != nil {
			return err
		}
		body, err := json.Marshal(saved)
		if err != nil {
			return err
		}
		if _, err := s.actions.SaveChange(ctx, Change{EntityType: "ticket_template", EntityID: groupID, Operation: "ticket_template.upsert", Payload: body}); err != nil {
			return err
		}
		result = saved
		return nil
	})
	return result, err
}
