// новый код chat: сводка в режиме SQLite только для чтения
package service

import (
	"context"
	"project/internal/access"
	"project/internal/models"
	"testing"
	"time"
)

// новый код chat: закрытые договоры и разделы не попадают в общие суммы.
func TestDashboardAccessSections(t *testing.T) {
	db, a, _, employee := approvalFixture(t)
	if err := db.AutoMigrate(&models.DailyAllowancePayment{}, &models.DailyAllowanceAccrual{}, &models.Task{}); err != nil {
		t.Fatal(err)
	}
	b := models.Agreement{Name: "Закрытый"}
	db.Create(&b)
	db.Create(&models.Expenses{AgreementId: a.ID, EmployeeCardId: employee.ID, Price: 123, Account: "company", ExpenseDate: "2026-01-15"})
	db.Create(&models.Expenses{AgreementId: b.ID, Price: 999, Account: "company", ExpenseDate: "2026-01-15"})
	s := access.Snapshot{a.ID: {"": true, "expenses": true}}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	read := func() Dashboard {
		t.Helper()
		result, err := ReadDashboard(db.WithContext(access.With(context.Background(), s)), start, start.AddDate(0, 1, 0), 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	result := read()
	if len(result.Agreements) != 1 || len(result.Rows) != 1 || result.Rows[0].Expense != 12300 || result.Rows[0].Payable != 0 || result.People != 0 {
		t.Fatalf("restricted totals: %+v", result)
	}
	s[a.ID]["timesheet"] = true
	result = read()
	if result.Days[30].ActualKopecks != 0 || result.ForecastDaily != 0 || result.Rows[0].Hours != 12 || result.Rows[0].MonthID == 0 || result.Rows[0].Payable != 0 {
		t.Fatalf("allowed timesheet: %+v", result)
	}
	delete(s[a.ID], "timesheet")
	s[a.ID]["accruals"] = true
	result = read()
	if result.Days[8].ActualKopecks != 0 || result.Days[9].ActualKopecks != 500000 || result.ForecastDaily != 500000 || result.Rows[0].Payable != 500000 || result.Rows[0].Hours != 0 {
		t.Fatalf("allowed accruals: %+v", result)
	}
}

func TestDashboardActual(t *testing.T) {
	days := []DashboardDay{{Date: "2026-01-01"}, {Date: "2026-01-02"}, {Date: "2026-01-03"}}
	addDashboardActual(days, []models.TimeSheet{{Date: days[0].Date, Status: "5,5"}, {Date: days[2].Date, Status: "11"}}, 10001, days[2].Date)
	addDashboardActual(days, nil, -500, days[1].Date)
	for i, want := range []int64{3334, 2834, 9501} {
		if days[i].ActualKopecks != want {
			t.Fatalf("day %d: %+v", i+1, days)
		}
	}
}

func TestDashboardReadsCurrentSalaryWithoutWriting(t *testing.T) {
	db, a, _, employee := approvalFixture(t)
	if err := db.AutoMigrate(&models.DailyAllowancePayment{}, &models.DailyAllowanceAccrual{}, &models.Task{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Expenses{AgreementId: a.ID, EmployeeCardId: employee.ID, Price: 187415.31, Account: "company", ExpenseDate: "2026-01-15"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("pragma query_only=on").Error; err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	result, err := ReadDashboard(db, start, start.AddDate(0, 1, 0), a.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 1 || result.Rows[0].Expense != 18741531 || result.Rows[0].Payable != 500000 || result.People != 1 || result.Days[9].Hours != 12 || result.Rows[0].Pending != 1 {
		t.Fatalf("неверная сводка: %+v", result)
	}
}
