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
	if err = db.AutoMigrate(&models.Company{}, &models.EmployeeCard{}); err != nil {
		t.Fatal(err)
	}
	run := func(method, body string, edit bool, code int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/company", strings.NewReader(body))
		r = r.WithContext(access.WithEmployeePermissions(r.Context(), access.EmployeePermissions{ManageUsers: edit, ManageAccess: edit, ViewEmployees: edit}))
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
	if err := db.Exec("UPDATE companies SET accounts=NULL, bank='Банк', account='00123456789012345678'").Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run("GET", "", false, 200), "00123456789012345678") {
		t.Fatal("Потерян прежний счёт")
	}
	run("PUT", `{"Name":"БРМ","Revision":2,"Accounts":[{"BIK":"123"}]}`, true, 400)
	run("PUT", `{"Name":"БРМ","Revision":2,"Accounts":[{"Account":"00123456789012345678"},{"Account":"00123456789012345678"}]}`, true, 400)
	run("PUT", `{"Name":"БРМ","Revision":2,"Accounts":[{"Account":"00123456789012345678"},{"Bank":"Второй","BIK":"012345678","Account":"00123456789012345679"}]}`, true, 200)
	if c, err := currentCompany(db); err != nil || len(c.Accounts) != 2 || c.Accounts[1].BIK != "012345678" {
		t.Fatalf("%+v %v", c, err)
	}
	run("PUT", `{"Name":"БРМ","Revision":3,"Accounts":[]}`, true, 200)
	if c, err := currentCompany(db); err != nil || len(c.Accounts) != 0 {
		t.Fatal("Удалённый счёт вернулся")
	}
	surname, job := "Иванов", "Директор"
	employee := models.EmployeeCard{Name: "Иван", Surname: &surname, Profession: &job}
	if err := db.Create(&employee).Error; err != nil {
		t.Fatal(err)
	}
	run("PUT", `{"Name":"БРМ","Revision":4,"DirectorID":99}`, true, 400)
	run("PUT", `{"Name":"БРМ","Revision":4,"DirectorID":1,"Position":"Подмена"}`, true, 200)
	if c, err := currentCompany(db); err != nil || c.Director != "Иванов Иван" || c.Position != job {
		t.Fatalf("%+v %v", c, err)
	}
	if err := db.Model(&employee).Update("profession", "Генеральный директор").Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run("GET", "", false, 200), "Генеральный директор") {
		t.Fatal("Должность не обновилась")
	}
}
