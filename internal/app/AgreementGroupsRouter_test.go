// новый код chat: BRM-3, проверка полного пути через HTTP и повторный запуск базы.
package app

import (
	"fmt"
	"net/http/httptest"
	"project/internal/access"
	"project/internal/config"
	"project/internal/database"
	"project/internal/handlers"
	"project/internal/models"
	"strings"
	"testing"
)

func TestBRM3AgreementGroups(t *testing.T) {
	t.Chdir(t.TempDir())
	prev, key := database.DB, config.JWTKey
	config.JWTKey = []byte("groups-test")
	database.InitDB()
	db := database.DB
	t.Cleanup(func() { sql, _ := database.DB.DB(); sql.Close(); database.DB = prev; config.JWTKey = key })
	user := models.User{Login: "groups-test"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	token, _ := handlers.GenerateToken(user.ID, user.Login)
	router := NewRouter()
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call("POST", "/api/agreements/create", `{"name":"А","disabled_groups":63,"is_office":true}`, 200)
	call("POST", "/api/agreements/create", `{"name":"Б"}`, 200)
	var a, b models.Agreement
	if db.Where("name=?", "А").First(&a).Error != nil || db.Where("name=?", "Б").First(&b).Error != nil || a.DisabledGroups != 63 || !a.IsOffice || b.DisabledGroups != 0 {
		t.Fatal(a, b)
	}
	grant := []string{"orders", "estimates", "contacts", "documents"}
	if err := access.Save(db, user.ID, access.Settings{Agreements: []access.AgreementSetting{{AgreementID: a.ID, Enabled: true, Sections: grant}, {AgreementID: b.ID, Enabled: true, Sections: grant}}}); err != nil {
		t.Fatal(err)
	}
	contact := models.AgreementContact{AgreementID: a.ID, FullName: "Проверка возврата"}
	if err := db.Create(&contact).Error; err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/agreements/%d", a.ID)
	update := func(mask uint) {
		call("POST", fmt.Sprintf("/api/agreements/update/%d", a.ID), fmt.Sprintf(`{"id":%d,"name":"А","disabled_groups":%d}`, a.ID, mask), 200)
	}
	call("GET", base+"/contacts", "", 403)
	call("GET", base+"/work-orders/statement-documents/1/excel", "", 403)
	call("GET", fmt.Sprintf("/api/agreements/%d/contacts", b.ID), "", 200)
	update(16)
	call("GET", base+"/orders", "", 403)
	call("GET", base+"/estimates", "", 200)
	if !strings.Contains(call("GET", base+"/contacts", "", 200), contact.FullName) {
		t.Fatal("contact missing")
	}
	update(32)
	call("GET", base+"/orders", "", 200)
	call("GET", base+"/estimates", "", 403)
	sql, _ := db.DB()
	sql.Close()
	database.InitDB()
	if err := database.DB.First(&a, a.ID).Error; err != nil || a.DisabledGroups != 32 || !a.IsOffice {
		t.Fatal(a, err)
	}
	update(0)
	call("GET", base+"/estimates", "", 200)
	call("GET", base+"/expenses", "", 403)
}
