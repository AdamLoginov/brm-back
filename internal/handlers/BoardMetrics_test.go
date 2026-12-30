package handlers

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"project/internal/access"
	"project/internal/models"
	"project/internal/service"
)

func TestBoardMetrics(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Agreement{}, &models.Expenses{}, &models.TimeSheet{}, &models.TimeSheetMonth{}, &models.EmployeeCard{}, &models.EmployeeDocuments{}, &models.Order{}, &models.OrderMaterial{}, &models.Tool{}, &models.Ppe{}, &models.MtrMaterial{}, &models.CompletedWorkAct{}, &models.TransferActLink{}, &models.WorkStatementDocument{}, &models.WorkOrderShift{}, &models.WorkOrderDay{}, &models.WorkOrderEmployee{}, &models.WorkOrderTask{}, &models.Task{}, &models.SalaryAdvance{}, &models.SalaryPenalty{}, &models.SalaryBonus{}, &models.SalaryDebt{}, &models.DailyAllowanceAccrual{}, &models.FinAccount{}, &models.FinSeries{}, &models.FinCategory{}, &models.FinPlan{}, &models.FinException{}, &models.FinPayment{}, &models.FinAdjustment{}, &models.FinFile{}, &models.Suplers{}); err != nil {
		t.Fatal(err)
	}
	b := board{db: db, uid: 1, today: "2026-01-21", through: "2026-01-31", rights: access.EmployeePermissions{ViewEmployees: true, ViewEmployeeSalary: true, CalendarView: true, CalendarBalance: true}, scope: access.Snapshot{}, names: map[uint]string{}, metrics: map[string]boardMetric{}, cache: map[string][]boardFact{}}
	var contracts []models.Agreement
	for i := 1; i <= 200; i++ {
		contracts = append(contracts, models.Agreement{Name: fmt.Sprintf("Test %d", i), Price: 100, Status: "Активный"})
	}
	if err := db.CreateInBatches(&contracts, 30).Error; err != nil {
		t.Fatal(err)
	}
	for _, a := range contracts {
		b.names[a.ID] = a.Name
		b.agreements = append(b.agreements, service.DashboardAgreement{ID: a.ID, Name: a.Name})
		b.scope[a.ID] = map[string]bool{"": true}
		for _, s := range access.Sections {
			b.scope[a.ID][s.Key] = true
		}
	}
	b.catalog()
	for _, row := range []any{
		&models.FinAccount{Date: "2025-01-01", Opening: 12002},
		&models.FinPlan{Date: "2026-01-29", Amount: 15000},
		&models.WorkOrderDay{ID: 1, Date: "2026-01-10"},
		&models.WorkOrderShift{ID: 1, AgreementID: 1, DayID: 1},
		&models.WorkOrderEmployee{ShiftID: 1, HoursHundredths: 800},
		&models.WorkOrderTask{ShiftID: 1, HoursHundredths: 500},
		&models.WorkOrderTask{ShiftID: 1, HoursHundredths: 300, Accounted: true},
		&models.CompletedWorkAct{AgreementID: 1, Period: "2026-01", Snapshot: models.ActSnapshot{Total: 4200, Hours: 250}},
		&models.SalaryBonus{AgreementID: 1, Year: 2026, Month: 1, AmountKopecks: 1012},
		&models.Expenses{AgreementId: 1, ExpenseDate: "2026-01-05", Price: 7.51, Account: "company"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	expected := map[string]float64{"forecast": -29.98, "balance": 120.02, "active": 200, "book": 8, "allocated": 5, "unallocated": 3, "actHours": 2.5, "acts": 42, "expense": 7.51}
	expected["bonus"] = 10.12
	for k, m := range b.metrics {
		q := boardQuery{Metric: k, From: "2026-01-01", To: "2026-01-31", Group: strings.Fields(m.Groups)[0]}
		v := b.query(q)
		if v.Error != "" {
			t.Errorf("%s %s", k, v.Error)
		}
		if n, ok := expected[k]; ok && (v.Value == nil || *v.Value != n) {
			t.Errorf("%s expected %v got %+v", k, n, v)
		}
	}
	t.Log("metrics", len(b.metrics), "time", time.Since(start))
}
