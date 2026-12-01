// --------- новый код chat: подписи записей с сотрудником и датой
package database

import (
	"slices"
	"testing"

	"gorm.io/gorm"
)

func TestActivityObject(t *testing.T) {
	db := activityTestDB(t)
	if err := db.Exec(`CREATE TABLE employee_cards (id INTEGER PRIMARY KEY, surname TEXT, name TEXT);
		CREATE TABLE time_sheets (id INTEGER PRIMARY KEY, employee_card_id INTEGER, date TEXT, status TEXT);
		CREATE TABLE salary_payment_drafts (id INTEGER PRIMARY KEY, employee_card_id INTEGER, amount_kopecks INTEGER);
		CREATE TABLE salary_advances (id INTEGER PRIMARY KEY, employee_card_id INTEGER, employee_name TEXT);
		CREATE TABLE warehouse_materials (id INTEGER PRIMARY KEY, name TEXT);
		INSERT INTO employee_cards VALUES (3,'Петров','Пётр');
		INSERT INTO time_sheets VALUES (10,3,'2026-11-28','П');
		INSERT INTO salary_payment_drafts VALUES (20,3,20000);
		INSERT INTO salary_advances VALUES (25,3,'Петров П. А.');
		INSERT INTO warehouse_materials VALUES (30,'Труба')`).Error; err != nil {
		t.Fatal(err)
	}
	err := WithActivityCapture(db, ActivityTables(), func(scoped *gorm.DB) error {
		if err := scoped.Exec(`UPDATE time_sheets SET status='11';
			UPDATE salary_payment_drafts SET amount_kopecks=10000;
			DELETE FROM salary_advances;
			DELETE FROM warehouse_materials;
			INSERT INTO time_sheets VALUES (11,4,'2026-11-29','12')`).Error; err != nil {
			return err
		}
		return SaveActivityChanges(scoped, 9)
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := db.Raw("SELECT object FROM activity_changes ORDER BY rowid").Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Отметка табеля № 10 · Петров Пётр · 28.11.2026",
		"Сохранённая выплата № 20 · Петров Пётр",
		"Аванс № 25 · Петров П. А.",
		"Материал склада № 30 · Труба",
		"Отметка табеля № 11 · Карточка сотрудника № 4 · 29.11.2026",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("подписи записей: %q, ожидаются: %q", got, want)
	}
}

// --------- конец нового кода chat
