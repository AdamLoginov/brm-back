package handlers

import (
	"project/internal/access"
	"project/internal/models"
	"project/internal/service"
	"testing"
)

func TestBoardScope(t *testing.T) {
	db := consumableTestDB(t)
	if err := db.AutoMigrate(&models.Expenses{}, &models.DashboardLayout{}, &models.WorkOrderDay{}, &models.WorkOrderShift{}, &models.WorkOrderEmployee{}, &models.WorkOrderTask{}, &models.Order{}, &models.OrderMaterial{}, &models.Ppe{}, &models.MtrMaterial{}); err != nil {
		t.Fatal(err)
	}
	for i := uint(1); i <= 2; i++ {
		if err := db.Create(&models.DashboardLayout{UserID: i, Name: "main", Config: "{}"}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&models.Expenses{AgreementId: i, Price: 12.34, ExpenseDate: "2026-01-03", Account: "company"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	b := board{db: db, rights: access.EmployeePermissions{}, scope: access.Snapshot{1: {"": true, "expenses": true, "work-orders": true, "orders": true, "ppe": true, "consumables": true}, 2: {"": true}}, names: map[uint]string{1: "A", 2: "B"}, metrics: map[string]boardMetric{}, cache: map[string][]boardFact{}}
	for i := uint(1); i <= 2; i++ {
		b.agreements = append(b.agreements, service.DashboardAgreement{ID: i})
	}
	b.catalog()
	q := boardQuery{Metric: "expense", From: "2026-01-01", To: "2026-01-31", Group: "agreement"}
	v := b.query(q)
	if v.Value == nil || *v.Value != 12.34 || len(v.Points) != 1 {
		t.Fatalf("%+v", v)
	}
	for _, k := range []string{"stock", "zero", "book", "ppe", "orders"} {
		q.Metric = k
		if x := b.query(q); x.Error != "" {
			t.Errorf("%s: %s", k, x.Error)
		}
	}
	for _, k := range []string{"balance", "pay", "staff", "hours", "acts"} {
		if _, ok := b.metrics[k]; ok {
			t.Error(k)
		}
	}
	q.Metric = "expense"
	q.IDs = []uint{2}
	if b.query(q).Value != nil {
		t.Fatal("forbidden agreement")
	}
}
