package service

import (
	"project/internal/models"
	"testing"
	"time"
)

func TestDocumentExpiryReminder(t *testing.T) {
	db, users := notificationFixture(t)
	if err := db.AutoMigrate(&models.SystemNotificationRule{}, &models.EmployeeCard{}, &models.CategoryEmployeeDocument{}, &models.EmployeeDocuments{}); err != nil {
		t.Fatal(err)
	}
	employee := models.EmployeeCard{Name: "Ivan"}
	category := models.CategoryEmployeeDocument{CategoryName: "Permit", HasExpiry: true}
	for _, record := range []any{&employee, &category} {
		if err := db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	doc := models.EmployeeDocuments{EmployeeCardID: employee.ID, CategoryEmployeeDocumentID: category.ID, ExpiresOn: "2026-12-18"}
	if err := db.Create(&doc).Error; err != nil {
		t.Fatal(err)
	}
	for i, day := range []int{10, 11, 12} {
		if err := checkDocumentExpiry(db, time.Date(2026, 12, day, 12, 0, 0, 0, taskTimeZone)); err != nil {
			t.Fatal(err)
		}
		var tasks []models.Task
		if err := db.Preload("Assignees").Find(&tasks).Error; err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if len(tasks) != 0 {
				t.Fatal("early reminder")
			}
			continue
		}
		if len(tasks) != 1 || len(tasks[0].Assignees) != len(users) || tasks[0].FromUserID != 0 || tasks[0].DueDate != doc.ExpiresOn {
			t.Fatalf("invalid reminder: %+v", tasks)
		}
	}

	// A new deadline stays pending while recipients are empty.
	rule := models.SystemNotificationRule{Kind: SystemNotificationsKey}
	if err := db.Save(&rule).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&doc).Update("expires_on", "2026-12-19").Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, taskTimeZone)
	if err := checkDocumentExpiry(db, now); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&models.Task{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("empty recipients: count=%d err=%v", count, err)
	}
	rule.UserIDs = []uint{users[1].ID}
	if err := db.Save(&rule).Error; err != nil {
		t.Fatal(err)
	}
	if err := checkDocumentExpiry(db, now); err != nil {
		t.Fatal(err)
	}
	var selected models.Task
	if err := db.Preload("Assignees").Where("due_date=?", "2026-12-19").First(&selected).Error; err != nil {
		t.Fatal(err)
	}
	if len(selected.Assignees) != 1 || selected.Assignees[0].ID != users[1].ID {
		t.Fatal("unexpected assignees")
	}
	var notices []models.Notification
	if err := db.Where("task_id=?", selected.ID).Find(&notices).Error; err != nil || len(notices) != 1 || notices[0].RecipientID != users[1].ID {
		t.Fatalf("unexpected notifications: %v, %v", notices, err)
	}
}

func TestMissingDocumentExpiry(t *testing.T) {
	db, _ := notificationFixture(t)
	if err := db.AutoMigrate(&models.SystemNotificationRule{}, &models.EmployeeCard{}, &models.CategoryEmployeeDocument{}, &models.EmployeeDocuments{}); err != nil {
		t.Fatal(err)
	}
	emp := models.EmployeeCard{Name: "Ivan"}
	category := models.CategoryEmployeeDocument{CategoryName: "Permit"}
	for _, v := range []any{&emp, &category} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	doc := models.EmployeeDocuments{EmployeeCardID: emp.ID, CategoryEmployeeDocumentID: category.ID, FileName: "permit.pdf"}
	if err := db.Create(&doc).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&doc).Update("expires_on", nil).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, taskTimeZone)
	check := func(day time.Time, want int) {
		t.Helper()
		if err := checkDocumentExpiry(db, day); err != nil {
			t.Fatal(err)
		}
		var tasks []models.Task
		if err := db.Order("id").Find(&tasks).Error; err != nil {
			t.Fatal(err)
		}
		if len(tasks) != want {
			t.Fatalf("got %d tasks, want %d", len(tasks), want)
		}
		if want > 0 && (tasks[0].DueDate != "2027-01-05" || tasks[0].Priority != 9) {
			t.Fatal(tasks[0].DueDate)
		}
	}
	check(now, 0)
	if err := db.Model(&category).Update("has_expiry", true).Error; err != nil {
		t.Fatal(err)
	}
	check(now, 1)
	check(now.AddDate(0, 0, 1), 1)
	if err := db.Model(&doc).Update("expires_on", "2027-01-06").Error; err != nil {
		t.Fatal(err)
	}
	check(now, 1)
	check(now.AddDate(0, 0, 1), 2)
	for _, step := range []struct {
		day      int
		priority uint
	}{{8, 1}, {9, 5}} {
		check(now.AddDate(0, 0, step.day), 2)
		var expiry models.Task
		if err := db.Last(&expiry).Error; err != nil || expiry.Priority != step.priority {
			t.Fatalf("priority=%d want %d err=%v", expiry.Priority, step.priority, err)
		}
	}
}
