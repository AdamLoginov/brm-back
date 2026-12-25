package handlers

import (
	"net/http/httptest"
	"project/internal/models"
	"strings"
	"testing"
)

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
