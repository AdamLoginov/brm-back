package handlers

import (
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"strings"
	"testing"
)

func TestCompanyProfile(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	defer sql.Close()
	if err = db.AutoMigrate(&models.Company{}); err != nil {
		t.Fatal(err)
	}
	run := func(method, body string, edit bool, code int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/company", strings.NewReader(body))
		r = r.WithContext(access.WithEmployeePermissions(r.Context(), access.EmployeePermissions{ManageUsers: edit, ManageAccess: edit}))
		w := httptest.NewRecorder()
		Company(w, database.WithRequestDB(r, db))
		if w.Code != code {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if !strings.Contains(run("GET", "", false, 200), "БРМ") {
		t.Fatal("Нет имени по умолчанию")
	}
	const initial = `{"Name":"БРМ","INN":"0012345678","ID":4}`
	run("PUT", initial, false, 403)
	run("PUT", `{"Name":"БРМ","INN":"12"}`, true, 400)
	run("PUT", initial, true, 200)
	run("PUT", `{"Name":"ООО БРМ","Revision":1}`, true, 200)
	run("PUT", `{"Name":"устарело","Revision":1}`, true, 409)
	c, e := currentCompany(db)
	if e != nil || c.ID != 1 || c.Name != "ООО БРМ" || c.INN != "" || c.Revision != 2 {
		t.Fatalf("%+v %v", c, e)
	}
}
