// новый код chat: BRM-2, офис и реальные права BRM-1 через HTTP.
package app

import (
	"encoding/json"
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

func TestBRM2OfficeRoutes(t *testing.T) {
	t.Chdir(t.TempDir())
	old, key := database.DB, config.JWTKey
	config.JWTKey = []byte("office-test")
	database.InitDB()
	db := database.DB
	t.Cleanup(func() { sql, _ := db.DB(); sql.Close(); database.DB = old; config.JWTKey = key })
	user := models.User{Login: "office-reader"}
	db.Create(&user)
	a, b := models.Agreement{Name: "Офис", Number: "A"}, models.Agreement{Name: "Второй", Number: "B"}
	db.Create(&a)
	db.Create(&b)
	permissions := access.Settings{Agreements: []access.AgreementSetting{{AgreementID: a.ID, Enabled: true}, {AgreementID: b.ID, Enabled: true}}}
	if err := access.Save(db, user.ID, permissions); err != nil {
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
	available := func(id uint, want bool) {
		t.Helper()
		path := "/api/agreement-office-availability"
		if id > 0 {
			path += fmt.Sprintf("?agreement_id=%d", id)
		}
		var result map[string]bool
		if err := json.Unmarshal([]byte(call("GET", path, "", 200)), &result); err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 || result["can_select"] != want {
			t.Fatal("availability", result)
		}
	}
	save := func(id uint, flag bool, want int) {
		call("POST", fmt.Sprintf("/api/agreements/update/%d", id), fmt.Sprintf(`{"id":%d,"name":"Договор %d","is_office":%t}`, id, id, flag), want)
	}
	available(0, true)
	save(a.ID, true, 200)
	// новый код chat: изменение реквизитов без поля офиса не должно освобождать назначение.
	call("POST", fmt.Sprintf("/api/agreements/update/%d", a.ID), fmt.Sprintf(`{"id":%d,"name":"Офис после изменения"}`, a.ID), 200)
	available(0, false)
	available(a.ID, true)
	available(b.ID, false)
	save(b.ID, true, 409)
	permissions.Agreements[0].Enabled = false
	if err := access.Save(db, user.ID, permissions); err != nil {
		t.Fatal(err)
	}
	available(0, false)
	available(b.ID, false)
	call("GET", fmt.Sprintf("/api/agreement-office-availability?agreement_id=%d", a.ID), "", 403)
	list := call("GET", "/api/agreements", "", 200)
	if strings.Contains(list, fmt.Sprintf(`"ID":%d,`, a.ID)) || strings.Contains(list, `"is_office":true`) {
		t.Fatal("hidden office leaked", list)
	}
	call("POST", fmt.Sprintf("/api/agreements/update/%d", a.ID), fmt.Sprintf(`{"id":%d,"is_office":false}`, a.ID), 403)
	call("POST", "/api/agreements/create", `{"name":"Второй офис","is_office":true}`, 409)
	permissions.Agreements[0].Enabled = true
	access.Save(db, user.ID, permissions)
	save(a.ID, false, 200)
	available(0, true)
	save(b.ID, true, 200)
	available(b.ID, true)
	available(a.ID, false)
}
