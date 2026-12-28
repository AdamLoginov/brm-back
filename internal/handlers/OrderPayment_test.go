package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"project/internal/models"
	"testing"
)

func TestOrderPaymentLifecycle(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.EmployeeCard{}, &models.User{}, &models.Expenses{}, &models.Order{}, &models.OrderMaterial{}); err != nil {
		t.Fatal(err)
	}
	employee := models.EmployeeCard{Name: "Иван"}
	if err := db.Create(&employee).Error; err != nil {
		t.Fatal(err)
	}
	u := models.User{Login: "test", EmployeeCardID: employee.ID}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	o := models.Order{AgreementID: 5, Materials: []models.OrderMaterial{{PriceOrder: 12.45, Quanity: 2.5}, {PriceOrder: 1, Quanity: 2}}}
	if err := db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := recordOrderPayment(db, o.ID, u.ID, orderPayment{UpdatedAt: o.UpdatedAt, Cents: 1}); err == nil {
		t.Fatal("wrong amount accepted")
	}
	for _, method := range []string{"PATCH", "DELETE"} {
		for range []int{1, 2} {
			if _, err := recordOrderPayment(db, o.ID, u.ID, orderPayment{UpdatedAt: o.UpdatedAt, Cents: 3313}); err != nil {
				t.Fatal(err)
			}
		}
		var expenses []models.Expenses
		if err := db.Preload("Category").Find(&expenses).Error; err != nil {
			t.Fatal(err)
		}
		if len(expenses) != 1 || expenses[0].Price != 33.13 || expenses[0].EmployeeCardId != employee.ID || expenses[0].Category.Name != "Заказ" || *expenses[0].OrderID != o.ID || expenses[0].AgreementId != 5 {
			t.Fatal("expense mismatch")
		}
		if err := db.First(&o, o.ID).Error; err != nil {
			t.Fatal(err)
		}
		if method == "PATCH" {
			a, b := o.Materials[0].ID, o.Materials[1].ID
			for _, ids := range [][]uint{{a}, {a, b}, {b, 999999}, {}} {
				payload, _ := json.Marshal(map[string]any{"updated_at": o.UpdatedAt, "status": "received", "received_ids": ids})
				req := httptest.NewRequest("PATCH", "/", bytes.NewReader(payload))
				req.SetPathValue("id", "1")
				rec := httptest.NewRecorder()
				ChangeOrderStatus(rec, req)
				want, count := 204, len(ids)
				if len(ids) == 2 && ids[1] != b {
					want = 409
				}
				var received, payments int64
				db.Model(&models.OrderMaterial{}).Where("order_id = ? AND received = ?", o.ID, true).Count(&received)
				db.Model(&models.Expenses{}).Where("order_id = ?", o.ID).Count(&payments)
				if err := db.First(&o, o.ID).Error; err != nil || rec.Code != want || received != int64(count) || payments != 1 || !o.IsPaid {
					t.Fatalf("receipt %v: %d %s, received %d, expenses %d", ids, rec.Code, rec.Body.String(), received, payments)
				}
			}
		}
		body, _ := json.Marshal(map[string]any{"updated_at": o.UpdatedAt, "status": "waiting"})
		r := httptest.NewRequest(method, "/", bytes.NewReader(body))
		r.SetPathValue("id", "1")
		w := httptest.NewRecorder()
		ChangeOrderStatus(w, r)
		if w.Code != 204 {
			t.Fatal(w.Body.String())
		}
		var count int64
		if err := db.Model(&models.Expenses{}).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("expense still present")
		}
		if method == "PATCH" {
			if err := db.First(&o, o.ID).Error; err != nil || o.IsPaid {
				t.Fatal("status mismatch")
			}
		} else if db.Model(&models.Order{}).Count(&count).Error != nil || count != 0 {
			t.Fatal("order still present")
		}
	}
}
