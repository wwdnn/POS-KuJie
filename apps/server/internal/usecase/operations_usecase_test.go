package usecase

import (
	"context"
	"testing"

	"github.com/thekujie/server/internal/gateway/sheets"
	"github.com/thekujie/server/internal/gateway/telegram"
)

// lama: TestSupportingFailuresRemainVisible (the gateways reject a missing destination in their own tests; this is the status the admin reads)
func TestOperationsStatusShowsSupportingFailures(t *testing.T) {
	uc := &OperationsUseCase{Sheets: sheets.New(""), Telegram: telegram.New("", "")}
	if err := uc.Sheets.ExportSession(context.Background(), "s1", map[string]int{}); err == nil {
		t.Fatal("missing sheets destination accepted")
	}
	if err := uc.Telegram.Alert(context.Background(), "backup", "disk full", true); err == nil {
		t.Fatal("missing telegram destination accepted")
	}

	errs := uc.Status()["integrations"].(map[string]any)["errors"].(map[string]string)
	if errs["telegram"] == "" {
		t.Fatalf("errors=%v", errs)
	}
}
