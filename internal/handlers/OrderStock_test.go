package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"project/internal/models"
	"strconv"
	"testing"
)

func TestOrderPartialMarketplace(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Order{}, &models.OrderMaterial{}, &models.Suplers{}, &models.Tool{}); err != nil {
		t.Fatal(err)
	}
	s := models.Suplers{Name: "Shop"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	o := models.Order{AgreementID: 8, SupplierID: &s.ID, IsPaid: true, Materials: []models.OrderMaterial{
		{ItemName: "A", Category: "Инструменты", Quanity: 10},
		{ItemName: "B", Category: "Без категории", Quanity: 1},
	}}
	if err := db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
	id, other := o.Materials[0].ID, o.Materials[1].ID
	check := func(status string, qty int, ids []uint, code int, want int64) {
		t.Helper()
		if err := db.First(&o, o.ID).Error; err != nil {
			t.Fatal(err)
		}
		var amounts map[uint]int
		if status == "batch" {
			amounts = map[uint]int{id: qty, other: 1}
		} else if status == "received" && qty > 0 {
			amounts = map[uint]int{id: qty}
		}
		body, _ := json.Marshal(map[string]any{"updated_at": o.UpdatedAt, "status": status, "quantity": qty, "item_id": id, "amounts": amounts, "received_ids": ids, "keep_partial": len(ids) > 0, "remove_mtr_ids": []uint{id}})
		r := httptest.NewRequest("PATCH", "/", bytes.NewReader(body))
		r.SetPathValue("id", strconv.Itoa(int(o.ID)))
		w := httptest.NewRecorder()
		changeOrderStatus(w, r, 1)
		var count int64
		var item models.OrderMaterial
		if w.Code != code || db.Model(&models.Tool{}).Count(&count).Error != nil || count != want ||
			db.First(&item, id).Error != nil || item.ReceivedQty != float64(want) || item.Received != (want == 10) {
			t.Fatalf("status %d %s, stock %d, received %v/%v", w.Code, w.Body.String(), count, item.ReceivedQty, item.Received)
		}
	}
	check("partial", 5, nil, 422, 0)
	check("batch", 5, nil, 422, 0)
	if err := db.Model(&s).Update("marketplace", true).Error; err != nil {
		t.Fatal(err)
	}
	check("partial", 5, nil, 204, 5)
	check("partial", 6, nil, 422, 5)
	check("received", 0, []uint{other}, 204, 5)
	check("partial", 3, nil, 204, 8)
	check("received", 0, []uint{id, other}, 204, 10)
	check("received", 0, []uint{}, 204, 0)
	check("batch", 11, nil, 422, 0)
	check("batch", 5, nil, 204, 5)
	var second models.OrderMaterial
	if db.First(&second, other).Error != nil || !second.Received || second.ReceivedQty != 1 {
		t.Fatal("second position not received")
	}
	check("batch", 2, nil, 409, 5)
	check("received", 2, []uint{other}, 204, 7)
	check("received", 0, []uint{id, other}, 204, 10)
}

func TestOrderStock(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Order{}, &models.OrderMaterial{}, &models.Tool{}, &models.Ppe{}, &models.Machinery{}, &models.MtrMaterial{}); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Expenses{}); err != nil {
		t.Fatal(err)
	}
	employee := models.EmployeeCard{Name: "Иван"}
	if err := db.Create(&employee).Error; err != nil {
		t.Fatal(err)
	}
	user := models.User{Login: "receipt", EmployeeCardID: employee.ID}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	order := models.Order{AgreementID: 8, Manual: true, Status: true}
	for _, category := range []string{"Инструменты", "СИЗ", "Материалы", "Расходники", "Спецтехника", "Без категории"} {
		order.Materials = append(order.Materials, models.OrderMaterial{ItemName: category, Quanity: 2, PriceOrder: 12.35, Category: category})
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	receive := func(ids []uint, want int, confirmed ...uint) {
		t.Helper()
		if err := db.First(&order, order.ID).Error; err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"updated_at": order.UpdatedAt, "status": "received", "received_ids": ids, "cents": 14820, "remove_mtr_ids": confirmed})
		r := httptest.NewRequest("PATCH", "/", bytes.NewReader(body))
		r.SetPathValue("id", strconv.Itoa(int(order.ID)))
		w := httptest.NewRecorder()
		changeOrderStatus(w, r, user.ID)
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	var ids []uint
	for _, item := range order.Materials {
		ids = append(ids, item.ID)
	}
	receive([]uint{ids[0], 999}, 409)
	var expenses []models.Expenses
	if db.Find(&expenses).Error != nil || len(expenses) != 0 {
		t.Fatal("payment not rolled back")
	}
	receive(ids[:1], 204)
	if db.First(&order, order.ID).Error != nil || !order.IsPaid || order.Status || db.Find(&expenses).Error != nil ||
		len(expenses) != 1 || expenses[0].Price != 148.20 || expenses[0].EmployeeCardId != employee.ID {
		t.Fatal("partial receipt must pay the entire order")
	}
	var count int64
	if db.Model(&models.Ppe{}).Count(&count).Error != nil || count != 0 {
		t.Fatal("unreceived item posted")
	}
	receive(ids, 204)
	receive([]uint{}, 422)
	other := models.Tool{Name: "Инструменты", AgreementID: order.AgreementID}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	receive(ids[1:], 204, ids[0])
	if db.Model(&models.Tool{}).Count(&count).Error != nil || count != 1 || db.First(&other, other.ID).Error != nil ||
		db.Model(&models.Ppe{}).Count(&count).Error != nil || count != 2 {
		t.Fatal("partial reversal affected unrelated stock")
	}
	if err := db.Delete(&other).Error; err != nil {
		t.Fatal(err)
	}
	receive([]uint{}, 204, ids...)
	for _, model := range []any{&models.Tool{}, &models.Ppe{}, &models.Machinery{}, &models.Consumable{}, &models.MtrMaterial{}} {
		if db.Model(model).Count(&count).Error != nil || count != 0 {
			t.Fatalf("remaining stock %T", model)
		}
	}
	receive(ids, 204)
	if db.Find(&expenses).Error != nil || len(expenses) != 1 {
		t.Fatal("duplicate payment")
	}
	if err := db.First(&order, order.ID).Error; err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"updated_at": order.UpdatedAt, "status": "cancelled", "remove_mtr_ids": ids})
	req := httptest.NewRequest("PATCH", "/", bytes.NewReader(body))
	req.SetPathValue("id", strconv.Itoa(int(order.ID)))
	w := httptest.NewRecorder()
	changeOrderStatus(w, req, user.ID)
	if w.Code != 204 || db.First(&order, order.ID).Error != nil || !order.Cancelled || order.IsPaid ||
		db.Find(&expenses).Error != nil || len(expenses) != 0 {
		t.Fatal("cancelled order still paid")
	}
	receive(ids, 204)
	if db.First(&order, order.ID).Error != nil || order.Cancelled || !order.IsPaid || db.Find(&expenses).Error != nil || len(expenses) != 1 {
		t.Fatal("failed to restore order")
	}
	for model, want := range map[any]int64{&models.Tool{}: 2, &models.Ppe{}: 2, &models.Machinery{}: 2, &models.Consumable{}: 1, &models.MtrMaterial{}: 1} {
		if err := db.Model(model).Where("agreement_id = ?", order.AgreementID).Count(&count).Error; err != nil || count != want {
			t.Fatalf("%T count %d: %v", model, count, err)
		}
	}
	var tool models.Tool
	var ppe models.Ppe
	var material models.MtrMaterial
	if db.First(&tool).Error != nil || tool.Name != "Инструменты" || tool.Status != "new" || tool.UsageStatus != "storage" || tool.EmployeeCardID != nil ||
		db.First(&ppe).Error != nil || ppe.PriceKopecks != 1235 || ppe.Size != "" || ppe.Category != "" ||
		db.First(&material).Error != nil || material.Quantity != 2 || material.AddedDate == "" {
		t.Fatal("unexpected stock data")
	}
}
