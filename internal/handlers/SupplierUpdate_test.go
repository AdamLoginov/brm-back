// новый код chat: редактирование поставщика и изоляция его контактов.
package handlers

import (
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"path/filepath"
	"project/internal/database"
	"project/internal/models"
	"strconv"
	"strings"
	"testing"
)

func TestSupplierAndManagerUpdate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "supplier.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	if err = db.AutoMigrate(&models.Suplers{}, &models.CategorySuppliers{}, &models.ManagerCard{}, &models.Dialog{}); err != nil {
		t.Fatal(err)
	}
	company := models.Suplers{Name: "Компания", CategorySuppliers: []models.CategorySuppliers{{Name: "Инструмент"}}}
	if err = db.Create(&company).Error; err != nil {
		t.Fatal(err)
	}
	manager := models.ManagerCard{FullName: "Иван", SupplierID: company.ID, Email: "old@example.org"}
	if err = db.Create(&manager).Error; err != nil {
		t.Fatal(err)
	}
	dialog := models.Dialog{ManagerCardID: manager.ID, EmailTo: manager.Email}
	if err = db.Create(&dialog).Error; err != nil {
		t.Fatal(err)
	}
	change := func(companyID uint, body string, contact bool) int {
		r := database.WithRequestDB(httptest.NewRequest("PUT", "/", strings.NewReader(body)), db)
		r.SetPathValue("id", strconv.Itoa(int(companyID)))
		w := httptest.NewRecorder()
		if contact {
			r.SetPathValue("managerId", strconv.Itoa(int(manager.ID)))
			UpdateSupplierManager(w, r)
		} else {
			UpdateSupplier(w, r)
		}
		return w.Code
	}
	if code := change(company.ID, `{"name":"Новая компания","link":"","category_id":[]}`, false); code != 204 {
		t.Fatal(code)
	}
	var saved models.Suplers
	if err = db.Preload("CategorySuppliers").First(&saved, company.ID).Error; err != nil || saved.Name != "Новая компания" || len(saved.CategorySuppliers) != 0 {
		t.Fatal(saved, err)
	}
	body := `{"full_name":"Иван Петров","email":"new@example.org","phone_number":"","position":"Директор","comment":"Звонить утром"}`
	if code := change(company.ID+1, body, true); code != 404 {
		t.Fatal(code)
	}
	if code := change(company.ID, body, true); code != 204 {
		t.Fatal(code)
	}
	if err = db.First(&manager, manager.ID).Error; err != nil || manager.Position != "Директор" || manager.Comment != "Звонить утром" {
		t.Fatal(manager, err)
	}
	if err = db.First(&dialog, dialog.ID).Error; err != nil || dialog.EmailTo != manager.Email {
		t.Fatal(dialog, err)
	}
}
