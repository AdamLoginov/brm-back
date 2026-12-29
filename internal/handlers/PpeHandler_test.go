// --------- новый код chat: цена до копеек, фильтрация договора и снятие закрепления
package handlers

import (
	"encoding/json"
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"project/internal/database"
	"project/internal/models"
	"strings"
	"testing"
)

func TestPpeCategories(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Ppe{}, &models.PpeSize{}); err != nil {
		t.Fatal(err)
	}
	call := func(method string, id uint, name string) models.PpeCategory {
		t.Helper()
		r := httptest.NewRequest(method, "/", strings.NewReader(fmt.Sprintf(`{"name":%q}`, name)))
		r.SetPathValue("id", fmt.Sprint(id))
		w := httptest.NewRecorder()
		PpeCategories(w, r)
		var result models.PpeCategory
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return result
	}
	category := call("POST", 0, " Обувь ")
	if category.Name != "Обувь" || call("POST", 0, "обувь").ID != category.ID {
		t.Fatal("duplicate category")
	}
	person := models.EmployeeCard{Name: "Иван"}
	db.Create(&person)
	item := models.Ppe{Category: "winter", CategoryID: &category.ID, EmployeeCardID: &person.ID}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	call("PUT", category.ID, "Сапоги")
	var saved models.Ppe
	if db.Preload("PpeCategory").First(&saved, item.ID).Error != nil || saved.PpeCategory == nil || saved.PpeCategory.Name != "Сапоги" {
		t.Fatal("rename failed")
	}
	call("DELETE", category.ID, "")
	var after models.Ppe
	if db.First(&after, item.ID).Error != nil || after.CategoryID != nil || after.Category != "winter" || after.EmployeeCardID == nil || *after.EmployeeCardID != person.ID {
		t.Fatal("category removal affected season or employee")
	}
}

func TestPpeAssignment(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Ppe{}); err != nil {
		t.Fatal(err)
	}
	row := models.Ppe{Name: "Костюм", Quantity: 3}
	employee := models.EmployeeCard{Name: "Иван"}
	if db.Create(&row).Error != nil || db.Create(&employee).Error != nil {
		t.Fatal("setup failed")
	}
	for _, status := range []int{200, 409} {
		body := fmt.Sprintf(`{"employee_card_id":%d,"issue_date":"2026-12-28"}`, employee.ID)
		r := httptest.NewRequest("PATCH", "/", strings.NewReader(body))
		r.SetPathValue("id", fmt.Sprint(row.ID))
		w := httptest.NewRecorder()
		AssignPpe(w, r)
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if db.First(&row, row.ID).Error != nil || row.EmployeeCardID == nil || *row.EmployeeCardID != employee.ID || row.Quantity != 3 || row.IssueDate != "2026-12-28" {
		t.Fatal("assignment failed")
	}
}

func TestPpeSizeDirectory(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Ppe{}); err != nil {
		t.Fatal(err)
	}
	employee := models.EmployeeCard{Name: "Иван"}
	db.Create(&employee)
	items := []models.Ppe{{Size: "XL", EmployeeCardID: &employee.ID}, {Size: "xl"}}
	if err := db.Create(&items).Error; err != nil {
		t.Fatal(err)
	}
	if err := models.InitPpeSizes(db); err != nil {
		t.Fatal(err)
	}
	var sizes []models.PpeSize
	if err := db.Find(&sizes).Error; err != nil || len(sizes) != 1 {
		t.Fatal("expected one size")
	}
	for _, method := range []string{"PUT", "DELETE"} {
		r := httptest.NewRequest(method, "/", strings.NewReader(`{"name":"XXL"}`))
		r.SetPathValue("id", fmt.Sprint(sizes[0].ID))
		w := httptest.NewRecorder()
		PpeSizes(w, r)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		var rows []models.Ppe
		if db.Order("id").Find(&rows).Error != nil || len(rows) != 2 || rows[0].EmployeeCardID == nil || *rows[0].EmployeeCardID != employee.ID {
			t.Fatal("assignment lost")
		}
		for _, row := range rows {
			if method == "PUT" && row.Size != "XXL" || method == "DELETE" && (row.Size != "" || row.SizeID != nil) {
				t.Fatal("size not updated")
			}
		}
	}
}

func TestPpeCRUDAndTransfer(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ppe.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	old := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = old; sqlDB, _ := db.DB(); sqlDB.Close() })
	if err := db.AutoMigrate(&models.Ppe{}, &models.PpeSize{}, &models.Tool{}); err != nil {
		t.Fatal(err)
	}
	a, b := models.Agreement{Name: "A"}, models.Agreement{Name: "B"}
	db.Create(&a)
	db.Create(&b)
	employee := models.EmployeeCard{Name: "Иван", AgreementID: b.ID}
	db.Create(&employee)
	call := func(handler http.HandlerFunc, id string, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatalf("status %d want %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}
	payload := func(price, category string, agreement, assignee uint) string {
		return fmt.Sprintf(`{"name":"Куртка","size":" 48–50 ","category":%q,"price":%q,"agreement_id":%d,"employee_card_id":%d}`, category, price, agreement, assignee)
	}
	for _, price := range []string{"-1", "1.234", "abc", "", "90071992547409.92"} {
		call(SavePpe, "", payload(price, "winter", a.ID, employee.ID), 400)
	}
	call(SavePpe, "", payload("0", "invalid", a.ID, employee.ID), 400)
	call(SavePpe, "", payload("0", "winter", 0, employee.ID), 400)
	call(SavePpe, "", payload("0", "winter", a.ID, 99999), 404)
	used := strings.Replace(payload("1234,56", "winter", a.ID, employee.ID), "{", `{"used":true,`, 1)
	w := call(SavePpe, "", used, 200)
	var row models.Ppe
	json.Unmarshal(w.Body.Bytes(), &row)
	if !row.Used || row.Quantity != 1 || row.PriceKopecks != 123456 || row.Size != "48–50" || row.EmployeeCardID == nil {
		t.Fatalf("saved: %+v", row)
	}
	call(SavePpe, "", payload("0", "summer", b.ID, 0), 200)
	w = call(ListPpe, fmt.Sprint(a.ID), "", 200)
	var rows []models.Ppe
	json.Unmarshal(w.Body.Bytes(), &rows)
	if len(rows) != 1 || rows[0].EmployeeCard == nil || rows[0].EmployeeCard.Name != "Иван" {
		t.Fatal("agreement list or employee preload")
	}
	w = call(ListPpe, "", "", 200)
	json.Unmarshal(w.Body.Bytes(), &rows)
	if len(rows) != 2 {
		t.Fatal("global list")
	}
	call(PutAgreementEmployeeCard, fmt.Sprint(employee.ID), fmt.Sprintf(`{"agreement_id":%d}`, b.ID), 200)
	var same models.Ppe
	db.First(&same, row.ID)
	if same.EmployeeCardID == nil {
		t.Fatal("unchanged agreement detached PPE")
	}
	call(PutAgreementEmployeeCard, fmt.Sprint(employee.ID), fmt.Sprintf(`{"agreement_id":%d}`, a.ID), 200)
	var detached models.Ppe
	db.First(&detached, row.ID)
	if detached.EmployeeCardID != nil {
		t.Fatal("transfer kept PPE")
	}
	call(SavePpe, fmt.Sprint(row.ID), payload("0", "demiseason", a.ID, 0), 200)
	var updated models.Ppe
	db.First(&updated, row.ID)
	if updated.PriceKopecks != 0 || updated.Category != "demiseason" || updated.EmployeeCardID != nil {
		t.Fatal("update")
	}
	db.Model(&employee).Update("status", true)
	call(SavePpe, fmt.Sprint(row.ID), payload("1", "winter", a.ID, employee.ID), 400)
	call(DeletePpe, fmt.Sprint(row.ID), "", 200)
	call(DeletePpe, fmt.Sprint(row.ID), "", 404)
	call(SavePpe, fmt.Sprint(row.ID), payload("1", "winter", a.ID, 0), 404)
	w = call(ListPpe, "", "", 200)
	json.Unmarshal(w.Body.Bytes(), &rows)
	if len(rows) != 1 {
		t.Fatal("deleted PPE remains visible")
	}
}

// --------- конец нового кода chat
