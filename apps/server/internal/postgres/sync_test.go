package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/thekujie/server/internal/application"
)

func syncFixture(t *testing.T) (*application.SyncService, *application.ActionService) {
	t.Helper()
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	if _, err := pool.Exec(context.Background(), `insert into staff_users(id,username,name,role,password_hash)
		values('staff-1','kasir','Kasir','cashier','hash')`); err != nil {
		t.Fatal(err)
	}
	return application.NewSyncService(runner, NewSyncRepository(runner)),
		application.NewActionService(runner, NewActionRepository(runner))
}

func writeChange(t *testing.T, actions *application.ActionService, id string) {
	t.Helper()
	payload := json.RawMessage(`{"n":1}`)
	_, err := actions.Execute(context.Background(), application.ActionCommand{
		ScopeType: "staff", ScopeID: "staff-1", ActionID: id, Type: "menu.set_availability",
		ActorID: "staff-1", ActorRole: "cashier", Request: payload,
		EntityType: "menu", EntityID: id,
	}, func(context.Context) (json.RawMessage, error) { return payload, nil })
	if err != nil {
		t.Fatal(err)
	}
}

func TestSyncReturnsOnlyChangesAfterTheCursor(t *testing.T) {
	sync, actions := syncFixture(t)
	ctx := context.Background()
	writeChange(t, actions, "a")
	writeChange(t, actions, "b")

	first, err := sync.Since(ctx, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Changes) != 1 || first.Changes[0].EntityID != "a" || !first.HasMore {
		t.Fatalf("halaman pertama salah: %+v", first)
	}
	second, err := sync.Since(ctx, first.Cursor, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Changes) != 1 || second.Changes[0].EntityID != "b" || second.HasMore {
		t.Fatalf("halaman kedua salah: %+v", second)
	}
	// Perangkat yang sudah mutakhir menanyakan lagi dan tidak dapat apa-apa.
	third, err := sync.Since(ctx, second.Cursor, 10)
	if err != nil || len(third.Changes) != 0 {
		t.Fatalf("perubahan terkirim ulang: %+v %v", third, err)
	}
}

// Basis data yang dipulihkan dari cadangan menomori ulang catatannya. Kursor
// lama harus ditolak, bukan diam-diam melompati semua yang terlewat.
func TestSyncRejectsCursorFromAnotherDatabase(t *testing.T) {
	sync, actions := syncFixture(t)
	writeChange(t, actions, "a")
	if _, err := sync.Since(context.Background(), "kafe-lain:0", 10); !errors.Is(err, application.ErrCursorExpired) {
		t.Fatalf("kursor dari basis data lain diterima: %v", err)
	}
	if _, err := sync.Since(context.Background(), "tanpa-posisi", 10); !errors.Is(err, application.ErrCursorExpired) {
		t.Fatalf("kursor rusak diterima: %v", err)
	}
}

// Perangkat yang offline seharian tidak boleh menarik seluruh riwayat dalam
// satu tanggapan.
func TestSyncCapsPageSize(t *testing.T) {
	sync, actions := syncFixture(t)
	for i := 0; i < 5; i++ {
		writeChange(t, actions, string(rune('a'+i)))
	}
	page, err := sync.Since(context.Background(), "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Changes) != 5 {
		t.Fatalf("jumlah perubahan salah: %d", len(page.Changes))
	}
	if application.MaxChangesPage != 100 {
		t.Fatalf("batas halaman berubah tanpa disengaja: %d", application.MaxChangesPage)
	}
}
