package handlers

import (
	"net/http/httptest"
	"project/internal/models"
	"strings"
	"testing"
)

func TestOrderEditPreservesInvoice(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Order{}, &models.OrderMaterial{}, &models.ManagerCard{}); err != nil {
		t.Fatal(err)
	}
	o := models.Order{AgreementID: 1, Manual: true, AttachmentID: 4, IsPaid: true, Materials: []models.OrderMaterial{{ItemName: "A", PriceOrder: 23}, {ItemName: "Remove"}}}
	if err := db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&o).Update("status", false)
	body := `{"agreement_id":1,"manual":true,"recipient":"Петров","materials":[{"ID":1,"item_name":"B","category":"СИЗ","quantity":2,"unit":"шт"},{"item_name":"C","category":"СИЗ","quantity":1,"unit":"шт"}]}`
	for _, tc := range []struct {
		body   string
		status int
	}{{strings.Replace(body, "ID\":1", "ID\":9", 1), 400}, {body, 204}} {
		r := httptest.NewRequest("POST", "/agreements/orders/1/update", strings.NewReader(tc.body))
		r.SetPathValue("id", "1")
		w := httptest.NewRecorder()
		EditOrder(w, r)
		if w.Code != tc.status {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
	}
	var saved models.Order
	if err := db.Preload("Materials").First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status || !saved.IsPaid || saved.AttachmentID != 4 || saved.Recipient != "Петров" || len(saved.Materials) != 2 || saved.Materials[0].PriceOrder != 23 || saved.Materials[0].ItemName != "B" || saved.Materials[1].ItemName != "C" {
		t.Fatal("order mismatch")
	}
}
