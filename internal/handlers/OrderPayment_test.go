package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"project/internal/models"
	"testing"
)

func TestOrderCategorySplit(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.EmployeeCard{}, &models.User{}, &models.Expenses{}, &models.Order{}, &models.OrderMaterial{}, &models.Ppe{}); err != nil {
		t.Fatal(err)
	}
	employee := models.EmployeeCard{Name: "Иван"}
	if err := db.Create(&employee).Error; err != nil {
		t.Fatal(err)
	}
	user := models.User{Login: "test", EmployeeCardID: employee.ID}
	a := models.ExpenseCategory{Name: "Обувь", NameKey: "обувь", MTRSections: []string{"mtr-ppe"}}
	b := models.ExpenseCategory{Name: "Доставка", NameKey: "доставка"}
	for _, row := range []any{&user, &a, &b} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	order := models.Order{AgreementID: 1, Manual: true, Materials: []models.OrderMaterial{
		{ItemName: "Сапоги", Unit: "шт", ExpenseCategoryID: a.ID, Quanity: 2, PriceOrder: 10.25},
		{ItemName: "Ботинки", Unit: "шт", ExpenseCategoryID: a.ID, Quanity: 1, PriceOrder: 5},
		{ItemName: "Доставка", Unit: "шт", ExpenseCategoryID: b.ID, Quanity: 1, PriceOrder: 3},
	}}
	w := httptest.NewRecorder()
	order, ok := prepareManualOrder(w, db, order)
	if !ok || db.Create(&order).Error != nil {
		t.Fatal(w.Body.String())
	}
	ids := []uint{order.Materials[0].ID, order.Materials[1].ID, order.Materials[2].ID}
	for _, status := range []string{"received", "waiting"} {
		body, _ := json.Marshal(map[string]any{"updated_at": order.UpdatedAt, "status": status, "received_ids": ids, "remove_mtr_ids": ids, "cents": 2850})
		req := httptest.NewRequest("PATCH", "/", bytes.NewReader(body))
		req.SetPathValue("id", "1")
		rec := httptest.NewRecorder()
		changeOrderStatus(rec, req, user.ID)
		if rec.Code != 204 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		var rows []models.Expenses
		var count int64
		db.Order("category_id").Find(&rows)
		db.Model(&models.Ppe{}).Count(&count)
		if status == "received" {
			if len(rows) != 2 || count != 3 || rows[0].Price != 25.5 || rows[1].Price != 3 || *rows[0].CategoryID != a.ID || *rows[1].CategoryID != b.ID {
				t.Fatal("wrong split or receipt")
			}
			for _, row := range rows {
				if *row.OrderID != order.ID || row.Name != "Заказ № 1 от "+order.CreatedAt.Local().Format("02.01.2006") {
					t.Fatal("missing order link")
				}
			}
			db.First(&order, order.ID)
			// Отмена получения сохраняет оплату и разрешает смену категории.
			reset, _ := json.Marshal(map[string]any{"updated_at": order.UpdatedAt, "status": "received", "received_ids": []uint{}, "remove_mtr_ids": ids})
			resetReq := httptest.NewRequest("PATCH", "/", bytes.NewReader(reset))
			resetReq.SetPathValue("id", "1")
			resetRec := httptest.NewRecorder()
			changeOrderStatus(resetRec, resetReq, user.ID)
			if resetRec.Code != 204 {
				t.Fatal(resetRec.Body.String())
			}
			for _, target := range []uint{a.ID, b.ID} {
				if err := db.First(&order, order.ID).Error; err != nil || !order.IsPaid {
					t.Fatal("payment lost")
				}
				order.Materials[2].ExpenseCategoryID = target
				edit, _ := json.Marshal(order)
				editReq := httptest.NewRequest("POST", "/", bytes.NewReader(edit))
				editReq.SetPathValue("id", "1")
				editRec := httptest.NewRecorder()
				EditOrder(editRec, editReq)
				if editRec.Code != 204 {
					t.Fatal(editRec.Code, editRec.Body.String())
				}
				var current []models.Expenses
				db.Order("category_id").Find(&current)
				if target == a.ID && (len(current) != 1 || current[0].Price != 28.5) ||
					target == b.ID && (len(current) != 2 || current[0].Price != 25.5 || current[1].Price != 3) {
					t.Fatal("wrong expense allocation")
				}
				for _, expense := range current {
					if expense.EmployeeCardId != employee.ID || expense.ExpenseDate != rows[0].ExpenseDate || expense.Name != rows[0].Name {
						t.Fatal("payment details changed")
					}
				}
			}
			db.First(&order, order.ID)
		} else if len(rows) != 0 || count != 0 {
			t.Fatal("reversal left expenses or stock")
		}
	}
}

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
