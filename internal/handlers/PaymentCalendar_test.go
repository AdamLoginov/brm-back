package handlers

import (
	"net/http/httptest"
	"strings"
	"project/internal/database"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"project/internal/access"
	"project/internal/models"
	"reflect"
	"testing"
)

func TestFinanceDates(t *testing.T) {
	r := models.FinSeries{Plan: models.FinPlan{Date: "2024-01-31"}, Period: "month", Every: 1, Day: 31, Count: 3}
	check := func(expected ...string) {
		t.Helper()
		var got []string
		occurrences(r, "2025-01-01", func(_, d string, _ int) bool { got = append(got, d); return true })
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("%v != %v", got, expected)
		}
	}
	check("2024-01-31", "2024-02-29", "2024-03-31")
	r.Weekend = "next"
	check("2024-01-31", "2024-02-29", "2024-04-01")
	r.Weekend = "prev"
	check("2024-01-31", "2024-02-29", "2024-03-29")
	r.Period = "week"
	r.Days = 10
	r.Weekend = ""
	check("2024-01-31", "2024-02-05", "2024-02-07")
	r.Period = "quarter"
	r.Week = 2
	r.Weekday = 1
	check("2024-04-08", "2024-07-08", "2024-10-14")
}
func TestFinanceLedger(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"))
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	defer sql.Close()
	if e = db.AutoMigrate(&models.FinAccount{}, &models.FinSeries{}, &models.FinCategory{}, &models.FinPlan{}, &models.FinException{}, &models.FinPayment{}, &models.FinAdjustment{}, &models.FinFile{}, &models.Agreement{}, &models.Suplers{}); e != nil {
		t.Fatal(e)
	}
	rights := access.EmployeePermissions{CalendarView: true, CalendarManage: true, CalendarCreate: true, CalendarEdit: true, CalendarDelete: true, CalendarRepeat: true, CalendarBalance: true, CalendarPay: true}
	scope := access.Snapshot{1: {"": true}}
	if e = db.Create(&models.Agreement{Name: "Договор"}).Error; e != nil {
		t.Fatal(e)
	}
	read := func() finance {
		f := finance{Today: "2024-04-01", rights: rights}
		if err := f.load(db, scope, "2024-12-31"); err != nil {
			t.Fatal(err)
		}
		return f
	}
	do := func(c finCommand, want bool) {
		t.Helper()
		f := read()
		err := db.Transaction(func(tx *gorm.DB) error { return f.write(tx, c) })
		if (err == nil) != want {
			t.Fatalf("%s %v", c.Action, err)
		}
	}
	for _, name := range []string{"Банк", "Касса"} {
		do(finCommand{Action: "account", Account: models.FinAccount{Name: name, Organization: "ООО", Date: "2024-01-01"}}, true)
	}
	p := models.FinPlan{Name: "Аренда", Amount: 10000, Account: 1, Agreement: 1, Date: "2024-01-31"}
	do(finCommand{Action: "save", Plan: p, Rule: models.FinSeries{Period: "month", Every: 1, Count: 3, Day: 31}}, true)
	for i := 0; i < 2; i++ {
		if len(read().Plans) != 3 {
			t.Fatal("дубликат")
		}
	}
	pay := finCommand{Action: "pay", Series: 1, Origin: p.Date, Payment: models.FinPayment{Date: p.Date, Account: 2, Amount: 4000}}
	do(pay, true)
	do(pay, false)
	pay.ID = 1
	pay.Payment.Amount = 7000
	do(pay, false)
	pay.Payment.Amount = 6000
	do(pay, true)
	do(pay, false)
	p.Date = "2024-02-28"
	p.Amount = 5000
	do(finCommand{Action: "save", Series: 1, Origin: "2024-02-29", Plan: p, Scope: "one"}, true)
	do(finCommand{Action: "pause", Series: 1}, true)
	if len(read().Plans) != 2 {
		t.Fatal("пауза")
	}
	do(finCommand{Action: "pause", Series: 1}, true)
	if len(read().Plans) != 3 {
		t.Fatal("возобновление")
	}
	p.Income = true
	do(finCommand{Action: "save", Plan: p, Done: true}, true)
	do(finCommand{Action: "adjust", Adjustment: models.FinAdjustment{Account: 1, Target: 2, Amount: 200, Date: p.Date}}, true)
	if len(read().Payments) != 3 {
		t.Fatal("оплаты")
	}
	scope = access.Snapshot{}
	f := read()
	if f.Balance || len(f.Plans)+len(f.Series)+len(f.Payments)+len(f.Adjustments) > 0 {
		t.Fatal("ограничение доступа")
	}
	do(pay, false)
	do(finCommand{Action: "save", Plan: p}, false)
	scope = access.Snapshot{1: {"": true}}
	do(finCommand{Action: "delete", Series: 1, Scope: "all"}, true)
	if len(read().Plans) != 2 || len(read().Payments) != 3 {
		t.Fatal("Удаление серии должно сохранить оплаченные записи")
	}
	if err := db.AutoMigrate(&models.ActivityLog{}, &models.ActivityChange{}); err != nil {
		t.Fatal(err)
	}
	const payload = `{"Action":"save","Plan":{"Name":"Тест","Amount":19999,"Date":"2024-01-01","Account":1,"Agreement":1},"Files":[{"Name":"a.txt","Data":"YWJj"}]}`
	post := func(tx *gorm.DB, permissions access.EmployeePermissions) int {
		req := httptest.NewRequest("POST", "/api/payment-calendar?through=2025-01-01", strings.NewReader(payload))
		ctx := access.WithEmployeePermissions(access.With(req.Context(), scope), permissions)
		w := httptest.NewRecorder()
		PaymentCalendar(w, database.WithRequestDB(req.WithContext(ctx), tx))
		return w.Code
	}
	if post(db, access.EmployeePermissions{}) != 403 || post(db, access.EmployeePermissions{CalendarView:true}) == 204 {
		t.Fatal("Запись без прав")
	}
	err := database.WithActivityJournal(db, models.ActivityLog{UserID:1, Action:"update", Object:"Платёжный календарь"}, func(tx *gorm.DB) bool {
		return post(tx, rights) == 204
	})
	if err != nil { t.Fatal(err) }
	var changes int64
	if err = db.Model(&models.ActivityChange{}).Count(&changes).Error; err != nil || changes < 2 || len(read().Files) != 1 {
		t.Fatalf("Не сохранены изменения или вложение: %d %v", changes, err)
	}
}
