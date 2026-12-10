// --------- новый код chat: BRM-1, реальные маршруты и действующие JWT/cookie.
package app

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"project/internal/access"
	"project/internal/config"
	"project/internal/database"
	"project/internal/handlers"
	"project/internal/models"
	"project/internal/service"
	"strings"
	"testing"
	"time"
)

func TestBRM1AccessRoutes(t *testing.T) {
	t.Chdir(t.TempDir())
	oldDB, oldKey := database.DB, config.JWTKey
	config.JWTKey = []byte("brm1-test-key")
	database.InitDB()
	db := database.DB
	t.Cleanup(func() { sql, _ := db.DB(); sql.Close(); database.DB = oldDB; config.JWTKey = oldKey })
	user := models.User{Login: "access-user"}
	db.Create(&user)
	a, b := models.Agreement{Name: "Первый", Number: "1"}, models.Agreement{Name: "Второй", Number: "2"}
	db.Create(&a)
	db.Create(&b)
	token, _ := handlers.GenerateToken(user.ID, user.Login)
	router := NewRouter()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	assert := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("want %d got %d: %s", status, w.Code, w.Body.String())
		}
	}
	assert(call("GET", "/api/employeecards", ""), 403)
	assert(call("GET", "/api/employeescard/1/detail", ""), 403)
	assert(call("GET", "/api/employee-options", ""), 200)
	// Пользователей можно смотреть отдельно от права менять их учётные записи.
	assert(call("GET", "/api/users", ""), 200)
	assert(call("POST", "/api/users/create", "{}"), 403)
	assert(call("POST", fmt.Sprintf("/api/users/update/%d", user.ID), "{}"), 403)
	assert(call("DELETE", fmt.Sprintf("/api/users/delete/%d", user.ID), ""), 403)
	assert(call("PUT", fmt.Sprintf("/api/users/%d/access", user.ID), `{"employee_permissions":{"view_employees":true,"edit_employees":true,"manage_access":true}}`), 403)
	employee := models.EmployeeCard{Name: "Проверка", SalaryRate: "9876", OfficiallyEmployed: true, MonthlySalaryKopecks: 3500000}
	if err := db.Create(&employee).Error; err != nil {
		t.Fatal(err)
	}
	assert(call("POST", "/api/employeescard/create", "{}"), 403)
	assert(call("DELETE", fmt.Sprintf("/api/employeescard/delete/%d", employee.ID), ""), 403)
	if err := db.Model(&access.Policy{}).Where("user_id=?", user.ID).Updates(map[string]any{"view_employees": true, "edit_employees": true, "manage_access": true}).Error; err != nil {
		t.Fatal(err)
	}
	// Кадровые права сами по себе не разрешают менять настройки пользователей.
	assert(call("PUT", fmt.Sprintf("/api/users/%d/access", user.ID), `{"agreements":[]}`), 403)
	if err := db.Model(&access.Policy{}).Where("user_id=?", user.ID).Update("manage_users", true).Error; err != nil {
		t.Fatal(err)
	}
	detail := call("GET", fmt.Sprintf("/api/employeescard/%d/detail", employee.ID), "")
	assert(detail, 200)
	if strings.Contains(detail.Body.String(), "salary_rate") || strings.Contains(detail.Body.String(), "monthly_salary_kopecks") {
		t.Fatal("hidden salary in profile")
	}
	assert(call("POST", fmt.Sprintf("/api/employeescard/%d/update", employee.ID), `{"name":"Новое имя","officially_employed":true,"salary_rate":"1","monthly_salary_kopecks":1}`), 200)
	if err := db.First(&employee, employee.ID).Error; err != nil || employee.SalaryRate != "9876" || employee.MonthlySalaryKopecks != 3500000 {
		t.Fatal("hidden salary overwritten", err)
	}
	assert(call("GET", fmt.Sprintf("/api/agreements/%d", a.ID), ""), 403)
	panel := call("GET", fmt.Sprintf("/api/users/%d/access", user.ID), "")
	assert(panel, 200)
	if !strings.Contains(panel.Body.String(), "Второй") {
		t.Fatal("panel missing closed agreement names")
	}
	// Новый аккаунт может настраивать другого пользователя, без admin.
	otherUser := models.User{Login: "other-user"}
	db.Create(&otherUser)
	assert(call("PUT", fmt.Sprintf("/api/users/%d/access", otherUser.ID), `{"deny_new":false,"agreements":[]}`), 204)
	input := access.Settings{DenyNew: true, Agreements: []access.AgreementSetting{{AgreementID: a.ID, Enabled: true, Sections: []string{"contacts", "work-timesheet"}}, {AgreementID: b.ID, Enabled: true, Sections: []string{"expenses"}}}}
	save := func() {
		raw, _ := json.Marshal(input)
		assert(call("PUT", fmt.Sprintf("/api/users/%d/access", user.ID), string(raw)), 204)
	}
	save()
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/contacts", a.ID), ""), 200)
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/contacts", b.ID), ""), 403)
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/expenses", a.ID), ""), 403)
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/expenses", b.ID), ""), 200)
	// Отдельный отчёт использует список книг и общие справочники без доступа к редактированию книги.
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/work-orders", a.ID), ""), 200)
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/work-references", a.ID), ""), 200)
	assert(call("POST", fmt.Sprintf("/api/agreements/%d/work-orders/books/create", a.ID), `{"year":2026,"month":12}`), 403)
	contact := models.AgreementContact{AgreementID: b.ID, FullName: "Скрытый"}
	db.Create(&contact)
	assert(call("PATCH", fmt.Sprintf("/api/agreements/%d/contacts/%d", a.ID, contact.ID), `{"full_name":"Подмена"}`), 403)
	month := models.TimeSheetMonth{AgreementID: b.ID, Month: 12, Year: 2026}
	db.Create(&month)
	assert(call("POST", "/api/agreements/timesheet/create", fmt.Sprintf(`[{"agreement_id":%d,"time_sheet_month_id":%d,"status":"12"}]`, a.ID, month.ID)), 403)
	// Файл привязан к фактическому заказу; наличие старой cookie ничего не открывает.
	path := filepath.Join(t.TempDir(), "bill.pdf")
	os.WriteFile(path, []byte("secret invoice"), 0600)
	file := models.Attachment{FilePath: path, FileName: "bill.pdf"}
	db.Create(&file)
	order := models.Order{AgreementID: b.ID, AttachmentID: file.ID}
	db.Omit("Agreement", "ManagerCard", "Materials", "Dialog").Create(&order)
	assert(call("GET", fmt.Sprintf("/api/attachment/%d", file.ID), ""), 403)
	cookieResponse := httptest.NewRecorder()
	cookieRequest := httptest.NewRequest("GET", "https://example.test/", nil)
	service.SetFileCookie(cookieResponse, cookieRequest, user.ID, time.Now().Add(time.Hour))
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/files/attachments/%d", file.ID), nil)
	req.AddCookie(cookieResponse.Result().Cookies()[0])
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	assert(out, 403)
	// Та же файловая сессия начинает и прекращает чтение сразу после сохранения прав.
	input.Agreements[1].Sections = []string{"expenses", "orders"}
	save()
	allowedFile := call("GET", fmt.Sprintf("/api/attachment/%d", file.ID), "")
	assert(allowedFile, 200)
	if allowedFile.Body.String() != "secret invoice" {
		t.Fatal("allowed file corrupted")
	}
	fileCall := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", fmt.Sprintf("/api/files/attachments/%d", file.ID), nil)
		r.AddCookie(cookieResponse.Result().Cookies()[0])
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	assert(fileCall(), 200)
	input.Agreements[1].Sections = []string{"expenses"}
	save()
	assert(fileCall(), 403)
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/work-orders/books/1/positions/excel", a.ID), ""), 403)
	// Снятие доступа действует с тем же JWT; другие договоры не меняются.
	input.Agreements[0].Enabled = false
	save()
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/contacts", a.ID), ""), 403)
	list := call("GET", "/api/agreements", "")
	assert(list, 200)
	if strings.Contains(list.Body.String(), "Первый") {
		t.Fatal("closed agreement leaked")
	}
	assert(call("GET", fmt.Sprintf("/api/agreements/%d/expenses", b.ID), ""), 200)
	// Общие API не раскрывают закрытый договор через связанные данные.
	tool := models.Tool{AgreementID: a.ID, Name: "secret-tool"}
	db.Create(&tool)
	tools := call("GET", "/api/tools", "")
	assert(tools, 200)
	if strings.Contains(tools.Body.String(), "secret-tool") {
		t.Fatal("global tools leaked")
	}
	assert(call("GET", "/api/dashboard?month=2026-12", ""), 200)
	// Изменение общего справочника не должно менять записи закрытого договора.
	category := models.ExpenseCategory{Name: "Защищённая", NameKey: "protected"}
	db.Create(&category)
	expense := models.Expenses{AgreementId: a.ID, Name: "closed expense", CategoryID: &category.ID}
	db.Create(&expense)
	assert(call("DELETE", fmt.Sprintf("/api/expense-categories/%d", category.ID), ""), 403)
	var saved models.Expenses
	db.First(&saved, expense.ID)
	if saved.CategoryID == nil {
		t.Fatal("closed expense changed through global category")
	}
}

// --------- конец нового кода chat
