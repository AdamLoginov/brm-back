package handlers

import (
	"net/http/httptest"
	"project/internal/models"
	"strings"
	"testing"
)

func TestMarketplaceOrderDelivery(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Suplers{}, &models.CategorySuppliers{}, &models.ManagerCard{}, &models.Order{}, &models.OrderMaterial{}); err != nil {
		t.Fatal(err)
	}
	supplier := models.Suplers{Name: "Test", Marketplace: true}
	if err := db.Create(&supplier).Error; err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	CreateManagerCrad(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"supplier_id":1}`)))
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
	body := `{"agreement_id":1,"supplier_id":1,"manual":true,"materials":[{"item_name":"A","quantity":1,"category":"СИЗ","unit":"шт","delivery_date":"2026-12-25"},{"item_name":"B","quantity":1,"category":"СИЗ","unit":"шт","delivery_date":"2026-12-27"}]}`
	number := "001-A/Б"
	body = strings.Replace(body, `"manual":true`, `"manual":true,"marketplace_number":" 001-A/Б "`, 1)
	for _, edit := range []bool{false, true} {
		if edit {
			body = strings.ReplaceAll(strings.ReplaceAll(body, `"item_name":"A"`, `"ID":1,"item_name":"A"`), `"item_name":"B"`, `"ID":2,"item_name":"B"`)
			body = strings.ReplaceAll(body, "12-27", "12-28")
			body = strings.Replace(body, number, "0002-Z", 1)
			number = "0002-Z"
		}
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		if edit {
			r.SetPathValue("id", "1")
			EditOrder(w, r)
		} else {
			CreateOrderHandler(w, r)
		}
		if w.Code >= 300 {
			t.Fatal(w.Body.String())
		}
		var o models.Order
		if err := db.Preload("Materials").First(&o).Error; err != nil {
			t.Fatal(err)
		}
		if o.MarketplaceNumber != number {
			t.Fatalf("marketplace number: got %q, want %q", o.MarketplaceNumber, number)
		}
		want := "2026-12-27"
		if edit {
			want = "2026-12-28"
		}
		if o.DeliveryDate != "" || len(o.Materials) != 2 || o.Materials[0].DeliveryDate != "2026-12-25" || o.Materials[1].DeliveryDate != want {
			t.Fatal("delivery mismatch")
		}
	}
}
