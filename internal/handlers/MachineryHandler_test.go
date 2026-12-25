package handlers

import (
	"context"
	"fmt"
	"net/http/httptest"
	"project/internal/access"
	"project/internal/models"
	"strings"
	"testing"
)

func TestMachinery(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Machinery{}); err != nil {
		t.Fatal(err)
	}
	a := models.Agreement{Name: "Договор"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	rights := access.Snapshot{a.ID: {"": true, "tools": true}}
	call := func(method, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/machinery", strings.NewReader(body))
		r.SetPathValue("id", "1")
		w := httptest.NewRecorder()
		Machinery(w, r.WithContext(access.With(context.Background(), rights)))
		if w.Code != status {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body)
		}
		return w.Body.String()
	}
	create := fmt.Sprintf(`{"name":"Кран","number":"001","condition":"good","agreement_id":%d,"comment":"Тест","location":"Цех"}`, a.ID)
	call("POST", create, 200)
	call("POST", strings.Replace(create, "good", "invalid", 1), 400)
	rights[a.ID]["tools"] = false
	call("POST", create, 403)
	call("DELETE", "", 404)
	if strings.TrimSpace(call("GET", "", 200)) != "[]" {
		t.Fatal("restricted record visible")
	}
	rights[a.ID]["tools"] = true
	call("PUT", strings.Replace(create, "good", "issues", 1), 200)
	call("PUT", `{"name":"Кран","condition":"broken"}`, 200)
	if got := call("GET", "", 200); !strings.Contains(got, "broken") || !strings.Contains(got, `"agreement_id":null`) {
		t.Fatal(got)
	}
	call("DELETE", "", 200)
	call("DELETE", "", 404)
}
