package database

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestOrderExpenseIndex(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "orders.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, sql := range []string{
		"CREATE TABLE expenses (order_id INTEGER, deleted_at DATETIME, order_part INTEGER DEFAULT 0)",
		"CREATE UNIQUE INDEX idx_expenses_order_id ON expenses(order_id)",
		"CREATE UNIQUE INDEX idx_active_order_expense ON expenses(order_id) WHERE deleted_at IS NULL",
		"INSERT INTO expenses VALUES (15, CURRENT_TIMESTAMP, 0)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	const pay = "INSERT INTO expenses VALUES (15, NULL, 0)"
	if db.Exec(pay).Error == nil {
		t.Fatal("legacy index did not block repeat payment")
	}
	for range 2 {
		if err := migrateOrderExpenseIndex(db); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(pay).Error; err != nil {
		t.Fatal(err)
	}
	if db.Exec(pay).Error == nil {
		t.Fatal("duplicate active expense accepted")
	}
	if err := db.Exec("INSERT INTO expenses VALUES (15, NULL, 2)").Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Table("expenses").Where("order_id = 15").Count(&count).Error; err != nil || count != 3 {
		t.Fatal("expense history was not preserved")
	}
}
