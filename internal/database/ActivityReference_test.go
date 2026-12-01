// --------- новый код chat: журнал сохраняет подписи справочников в момент действия
package database

import (
	"encoding/json"
	"strings"
	"testing"

	"project/internal/models"

	"gorm.io/gorm"
)

func TestActivityReferenceValues(t *testing.T) {
	db := activityTestDB(t)
	if err := db.Exec(`CREATE TABLE agreements (id INTEGER PRIMARY KEY, short_name TEXT, name TEXT);
		CREATE TABLE employee_cards (id INTEGER PRIMARY KEY, surname TEXT, agreement_id INTEGER);
		CREATE TABLE expense_categories (id INTEGER PRIMARY KEY, name TEXT);
		CREATE TABLE expenses (id INTEGER PRIMARY KEY, category_id INTEGER);
		CREATE TABLE tools (id INTEGER PRIMARY KEY, employee_card_id INTEGER);
		CREATE TABLE manager_cards (id INTEGER PRIMARY KEY, supplier_id INTEGER);
		CREATE TABLE time_sheet_months (id INTEGER PRIMARY KEY, hidden_employee_ids TEXT);
		INSERT INTO agreements VALUES (10,'Первый','Договор один'), (20,'','Договор два');
		INSERT INTO employee_cards VALUES (3,'Иванов',10);
		INSERT INTO expense_categories VALUES (7,'Бензин'),(8,'Запчасти');
		INSERT INTO tools VALUES (1,NULL);
		INSERT INTO manager_cards VALUES (1,111);
		INSERT INTO time_sheet_months VALUES (1,'[]')`).Error; err != nil {
		t.Fatal(err)
	}
	err := WithActivityCapture(db, ActivityTables(), func(scoped *gorm.DB) error {
		if err := scoped.Exec(`UPDATE employee_cards SET agreement_id=20;
			INSERT INTO expenses VALUES (1,7);
			UPDATE expenses SET category_id=8;
			UPDATE expenses SET category_id=NULL;
			DELETE FROM expense_categories WHERE id=8;
			UPDATE tools SET employee_card_id=3;
			UPDATE manager_cards SET supplier_id=222;
			UPDATE time_sheet_months SET hidden_employee_ids='[3,999]'`).Error; err != nil {
			return err
		}
		return SaveActivityChanges(scoped, 9)
	})
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	if err := db.Raw("SELECT fields FROM activity_changes WHERE action != 'delete' ORDER BY rowid").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	want := []struct{ field, old, new string }{
		{"Договор", "Первый", "Договор два"},
		{"Категория", "", "Бензин"},
		{"Категория", "Бензин", "Запчасти"},
		{"Категория", "Запчасти", ""},
		{"Сотрудник", "", "Иванов"},
		{"Поставщик", "", ""}, // В этой схеме нет таблицы поставщиков.
		{"Скрытые сотрудники", "", "Иванов"},
	}
	if len(rows) != len(want) {
		t.Fatalf("строки журнала: %v", rows)
	}
	value := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	for i, w := range want {
		var fields []models.ActivityFieldChange
		if err := json.Unmarshal([]byte(rows[i]), &fields); err != nil || len(fields) != 1 ||
			fields[0].Label != w.field || value(fields[0].Before) != w.old || value(fields[0].After) != w.new {
			t.Fatalf("строка %d: %s (%v)", i, rows[i], err)
		}
	}
}

func TestActivityConditionalValues(t *testing.T) {
	db := activityTestDB(t)
	err := db.Exec(`CREATE TABLE employee_cards (id INTEGER PRIMARY KEY, officially_employed INTEGER, employment_order_number TEXT);
		INSERT INTO employee_cards VALUES (1,0,'скрытый приказ')`).Error
	if err != nil {
		t.Fatal(err)
	}
	err = WithActivityCapture(db, ActivityTables(), func(scoped *gorm.DB) error {
		if err := scoped.Exec(`UPDATE employee_cards SET officially_employed=1, employment_order_number='Приказ А';
			UPDATE employee_cards SET employment_order_number='Приказ Б';
			UPDATE employee_cards SET officially_employed=0, employment_order_number='скрытый приказ'`).Error; err != nil {
			return err
		}
		return SaveActivityChanges(scoped, 11)
	})
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	if err := db.Raw("SELECT fields FROM activity_changes ORDER BY rowid").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || strings.Contains(strings.Join(rows, ""), "скрытый приказ") {
		t.Fatalf("скрытые значения попали в историю: %v", rows)
	}
	var fields []models.ActivityFieldChange
	if err := json.Unmarshal([]byte(rows[1]), &fields); err != nil || len(fields) != 2 || fields[0].Label != "Устроен официально" ||
		fields[0].Before == nil || *fields[0].Before != "Да" || fields[0].After == nil || *fields[0].After != "Да" ||
		fields[1].Before == nil || *fields[1].Before != "Приказ А" || fields[1].After == nil || *fields[1].After != "Приказ Б" {
		t.Fatalf("состояние формы при изменении приказа: %s (%v)", rows[1], err)
	}
}

// --------- конец нового кода chat
