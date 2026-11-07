package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func resetSettingsTest(t *testing.T, pool dbExecutor) {
	t.Helper()
	reset := func() {
		pool.Exec(context.Background(), `update cash_settings set cash_rounding_mode='none', rounding_multiple_rp=0, takeaway_fee_rp=$1, revision=1 where id=true`, domain.TakeawayFeeRp)
	}
	reset()
	t.Cleanup(reset)
}

func TestSettingsRepositoryStartsFromSeededDefaults(t *testing.T) {
	runner, pool := openTransactionTest(t)
	resetSettingsTest(t, pool)
	service := application.NewSettingsService(runner, NewSettingsRepository(runner))
	current, err := service.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if current.Mode != "none" || current.MultipleRp != 0 || current.TakeawayFeeRp != domain.TakeawayFeeRp || current.Revision < 1 {
		t.Fatalf("settings awal tidak sesuai: %+v", current)
	}
}

func TestSettingsRepositoryBumpsRevisionOnEveryUpdate(t *testing.T) {
	runner, pool := openTransactionTest(t)
	resetSettingsTest(t, pool)
	service := application.NewSettingsService(runner, NewSettingsRepository(runner))
	before, err := service.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	updated, err := service.Update(context.Background(), domain.RoundingSettings{Mode: "up", MultipleRp: 500, TakeawayFeeRp: 3000})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != before.Revision+1 {
		t.Fatalf("revisi tidak naik satu: sebelum=%d sesudah=%d", before.Revision, updated.Revision)
	}
	reread, err := service.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if reread != updated {
		t.Fatalf("hasil baca ulang beda: %+v vs %+v", reread, updated)
	}
}

// Dua admin menyimpan bersamaan harus menghasilkan dua revisi berbeda, bukan
// dua orang yang sama-sama mengira revisinya yang terakhir.
func TestSettingsRepositoryConcurrentUpdatesProduceDistinctRevisions(t *testing.T) {
	runner, pool := openTransactionTest(t)
	resetSettingsTest(t, pool)
	service := application.NewSettingsService(runner, NewSettingsRepository(runner))
	var wait sync.WaitGroup
	revisions := make(chan int64, 2)
	for _, fee := range []int64{4000, 5000} {
		wait.Add(1)
		go func(fee int64) {
			defer wait.Done()
			updated, err := service.Update(context.Background(), domain.RoundingSettings{Mode: "down", MultipleRp: 1000, TakeawayFeeRp: fee})
			if err != nil {
				t.Error(err)
				return
			}
			revisions <- updated.Revision
		}(fee)
	}
	wait.Wait()
	close(revisions)
	seen := map[int64]bool{}
	for revision := range revisions {
		if seen[revision] {
			t.Fatalf("dua pembaruan memakai revisi sama: %d", revision)
		}
		seen[revision] = true
	}
	if len(seen) != 2 {
		t.Fatalf("revisi terkumpul=%d", len(seen))
	}
}

func TestSettingsRepositoryRejectsIncoherentRounding(t *testing.T) {
	runner, pool := openTransactionTest(t)
	resetSettingsTest(t, pool)
	service := application.NewSettingsService(runner, NewSettingsRepository(runner))
	cases := []domain.RoundingSettings{
		{Mode: "up", MultipleRp: 0, TakeawayFeeRp: 2000},
		{Mode: "none", MultipleRp: 500, TakeawayFeeRp: 2000},
		{Mode: "sideways", MultipleRp: 500, TakeawayFeeRp: 2000},
		{Mode: "up", MultipleRp: 500, TakeawayFeeRp: -1},
	}
	before, err := service.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if _, err := service.Update(context.Background(), c); !errors.Is(err, application.ErrInvalidSettings) {
			t.Fatalf("%+v seharusnya ditolak, err=%v", c, err)
		}
	}
	after, err := service.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("penolakan tetap mengubah data: %+v vs %+v", before, after)
	}
}
