package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
	"golang.org/x/crypto/bcrypt"
	"time"
)

func seed(ctx context.Context, s store.Store) error {
	hash, err := bcrypt.GenerateFromPassword([]byte("development-only"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	for _, u := range []domain.StaffUser{{ID: "admin", Username: "admin", Name: "Admin", Role: domain.Admin, PasswordHash: string(hash), Active: true}, {ID: "cashier", Username: "cashier", Name: "Kasir", Role: domain.Cashier, PasswordHash: string(hash), Active: true}} {
		if err = s.AddUser(ctx, u); err != nil {
			return err
		}
	}
	admin := domain.StaffUser{ID: "admin", Role: domain.Admin}
	examples := []struct {
		kind    string
		payload any
	}{
		{"catalog.upsert_category", map[string]any{"category_id": "drinks", "name": "Minuman", "active": true, "version": 0}},
		{"catalog.upsert_work_group", map[string]any{"group_id": "bar", "name": "Bar", "active": true, "version": 0}},
		{"catalog.upsert_menu", map[string]any{"menu_id": "iced-coffee", "category_id": "drinks", "work_group_id": "bar", "name": "Kopi Susu Es", "price_rp": 22000, "active": true, "version": 0}},
		{"catalog.upsert_option_group", map[string]any{"group_id": "sugar", "name": "Gula", "min": 0, "max": 1, "required": false, "options": []map[string]any{{"option_id": "less", "name": "Sedikit", "price_rp": 0, "active": true}}, "version": 0}},
		{"table.upsert", map[string]any{"table_id": "t1", "name": "Meja 1", "code": "T1", "active": true, "version": 0}},
	}
	for i, e := range examples {
		body, _ := json.Marshal(e.payload)
		_, err = s.ApplyAction(ctx, admin, store.Action{ID: fmt.Sprintf("dev-seed-%d", i), Type: e.kind, Payload: body, OccurredAt: time.Now().UTC()})
		if err != nil {
			return err
		}
	}
	return nil
}
