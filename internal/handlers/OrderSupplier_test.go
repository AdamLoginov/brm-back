package handlers

import (
	"net/http/httptest"
	"project/internal/access"
	"project/internal/models"
	"strings"
	"testing"
)

func TestOrderSupplierHistory(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Suplers{}, &models.ManagerCard{}, &models.Order{}, &models.OrderMaterial{}, &models.Email{}); err != nil {
		t.Fatal(err)
	}
	post := func(body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		CreateOrderHandler(w, httptest.NewRequest("POST", "/order/create", strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
	}
	post(`{"manual":true,"agreement_id":1,"supplier_name":"Ошибка"}`, 400)
	post(`{"manual":true,"agreement_id":1,"supplier_name":" Кабель  РФ ","materials":[{"item_name":"Трос","category":"Расходники","unit":"м","quantity":2}]}`, 200)
	post(`{"agreement_id":2,"supplier_name":"кабель рф","materials":[{"material_id":1,"quantity":1}]}`, 200)
	var suppliers []models.Suplers
	if err := db.Find(&suppliers).Error; err != nil || len(suppliers) != 1 || suppliers[0].Name != "Кабель РФ" {
		t.Fatalf("suppliers: %v %v", suppliers, err)
	}
	var count int64
	if err := db.Model(&models.Email{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("unexpected mail", count, err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	scope := access.Snapshot{1: {"": true, "orders": true}}
	for n := 1; n <= 2; n++ {
		history, err := supplierPurchases(req.WithContext(access.With(req.Context(), scope)), suppliers[0].ID)
		if err != nil || len(history) != n || history[n-1].Items[0].Name != "Трос" {
			t.Fatalf("history: %v %v", history, err)
		}
		scope[2] = map[string]bool{"": true, "orders": true}
	}
}
