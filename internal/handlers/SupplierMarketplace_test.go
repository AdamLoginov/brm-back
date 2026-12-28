package handlers

import (
	"net/http/httptest"
	"project/internal/models"
	"strings"
	"testing"
)

func TestSupplierContacts(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Suplers{}, &models.CategorySuppliers{}); err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{
		`{"name":"Test","phones":["+7(900)-123-45-67","+7(800)-123-45-68"],"emails":["one@example.org","two@example.org"]}`,
		`{"name":"Test","marketplace":true,"phones":[],"emails":[]}`,
		`{"name":"Test","marketplace":false}`,
		`{"name":"Test","phones":[],"emails":[]}`,
	} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		if i == 0 {
			CreateSupler(w, req)
		} else {
			req.SetPathValue("id", "1")
			UpdateSupplier(w, req)
		}
		want := 2
		if i == 3 {
			want = 0
		}
		var saved models.Suplers
		if w.Code >= 300 || db.First(&saved).Error != nil || len(saved.Phones) != want || len(saved.Emails) != want {
			t.Fatalf("step %d: %s %+v", i, w.Body.String(), saved)
		}
	}
}

func TestSupplierMarketplace(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Suplers{}, &models.CategorySuppliers{}); err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{`{"name":"Test","marketplace":true}`, `{"name":"Test"}`, `{"name":"Test","marketplace":false}`} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		if i == 0 {
			CreateSupler(w, r)
		} else {
			r.SetPathValue("id", "1")
			UpdateSupplier(w, r)
		}
		var company models.Suplers
		if w.Code >= 300 || db.First(&company).Error != nil || company.Marketplace != (i < 2) {
			t.Fatalf("step %d: %s", i, w.Body.String())
		}
	}
}
