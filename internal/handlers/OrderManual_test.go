package handlers

import (
	"net/http/httptest"
	"project/internal/models"
	"strings"
	"testing"
)

func TestManualOrder(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Suplers{}, &models.Order{}, &models.OrderMaterial{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Suplers{Name: "База"}).Error; err != nil {
		t.Fatal(err)
	}
	body := `{"agreement_id":1,"manual":true,"supplier_id":1,"delivery_date":"2026-12-28","recipient":"Иван","materials":[{"item_name":"Трос","unit":"м","quantity":2.5,"category":"Расходники","product_url":"https://example.com"},{"item_name":"Каска","unit":"шт","quantity":1,"category":"СИЗ"}]}`
	for _, tc := range []struct {
		body   string
		status int
	}{{strings.Replace(body, "https://", "javascript:", 1), 400}, {body, 200}} {
		w := httptest.NewRecorder()
		CreateOrderHandler(w, httptest.NewRequest("POST", "/order/create", strings.NewReader(tc.body)))
		if w.Code != tc.status {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
	}
	var order models.Order
	if err := db.Preload("Materials.Materials").Preload("ManagerCard").First(&order).Error; err != nil {
		t.Fatal(err)
	}
	if !order.Manual || order.SupplierName != "База" || order.ManagerCardID != nil || len(order.Materials) != 2 || order.Materials[0].Quanity != 2.5 || order.Materials[0].MaterialID != nil || order.Materials[1].ItemName != "Каска" {
		t.Fatal("manual order mismatch")
	}
}
