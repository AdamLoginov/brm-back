package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"project/internal/models"
	"strconv"
	"testing"
)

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
