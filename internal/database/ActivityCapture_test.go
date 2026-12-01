// --------- новый код chat: точность, откат и изоляция по соединению
package database

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func activityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "activity.db")+"?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	if err := db.Exec(`CREATE TABLE samples (id INTEGER PRIMARY KEY, label TEXT, price INTEGER, secret TEXT, deleted_at TEXT);
		CREATE TABLE activity_changes (activity_log_id INTEGER, object TEXT, action TEXT, fields TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

// Сохраняет результат изолированной проверки триггеров для чтения после возврата соединения.
func SaveActivityChanges(scoped *gorm.DB, activityLogID uint) error {
	return scoped.Exec(`INSERT INTO main.activity_changes(activity_log_id, object, action, fields)
		SELECT ?, object, action, fields FROM temp._brm_audit_rows ORDER BY rowid`, activityLogID).Error
}

func TestActivityCapture(t *testing.T) {
	db := activityTestDB(t)
	pool, _ := db.DB()
	pool.SetMaxOpenConns(1)
	spec := []ActivityTable{
		{Name: "samples", Label: "Материал", Fields: []ActivityField{
			{Name: "label", Label: "Название"},
			{Name: "price", Label: "Цена", Format: "kopecks"},
			{Name: "secret", Label: "Пароль", Hidden: true},
			{Name: "not_migrated_yet", Label: "Отсутствует"},
		}},
		{Name: "not_migrated_yet", Label: "Отсутствует"},
	}
	err := WithActivityCapture(db, spec, func(scoped *gorm.DB) error {
		if err := scoped.Exec("INSERT INTO samples VALUES(1,'До',-1,'secret-A',NULL)").Error; err != nil {
			return err
		}
		rolledBack := errors.New("откат")
		err := scoped.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("UPDATE samples SET label='откат'").Error; err != nil {
				return err
			}
			return rolledBack
		})
		if !errors.Is(err, rolledBack) {
			t.Fatalf("unexpected rollback: %v", err)
		}
		if err := scoped.Exec(`UPDATE samples SET label='После',secret='secret-B';
			UPDATE samples SET price=price;
			UPDATE samples SET deleted_at='2026-01-01';
			UPDATE samples SET deleted_at=NULL;
			DELETE FROM samples`).Error; err != nil {
			return err
		}
		return scoped.Transaction(func(tx *gorm.DB) error { return SaveActivityChanges(tx, 7) })
	})
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Object, Action, Fields string }
	if err := db.Raw("SELECT object,action,fields FROM activity_changes WHERE activity_log_id=7 ORDER BY rowid").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	want := []string{"create", "update", "delete", "create", "delete"}
	if len(rows) != len(want) {
		t.Fatalf("unexpected events: %+v", rows)
	}
	for i, row := range rows {
		if row.Object != "Материал № 1" || row.Action != want[i] || strings.Contains(row.Fields, "secret-") || strings.Contains(row.Fields, "откат") {
			t.Fatalf("unexpected event: %+v", row)
		}
	}
	if !strings.Contains(rows[0].Fields, "-0,01 ₽") {
		t.Fatalf("price: %s", rows[0].Fields)
	}
	var fields []struct {
		Label, Before, After *string
		Hidden               bool
	}
	if err := json.Unmarshal([]byte(rows[1].Fields), &fields); err != nil || len(fields) != 2 || *fields[0].Before != "До" || *fields[0].After != "После" ||
		!fields[1].Hidden || fields[1].Before != nil || fields[1].After != nil {
		t.Fatalf("unexpected changes: %s, %v", rows[1].Fields, err)
	}
	// После запроса соединение возвращается в тот же пул: старые триггеры не собирают фоновые записи.
	if err := db.Exec("INSERT INTO samples(id,label) VALUES(2,'Фон')").Error; err != nil {
		t.Fatal(err)
	}
	var staged int
	if err := db.Raw("SELECT count(*) FROM temp._brm_audit_rows").Scan(&staged).Error; err != nil || staged != 0 {
		t.Fatalf("staging after request: %d (%v)", staged, err)
	}
}

func TestActivityCaptureConcurrentAttribution(t *testing.T) {
	db := activityTestDB(t)
	spec := []ActivityTable{{Name: "samples", Label: "Материал", Fields: []ActivityField{{Name: "label", Label: "Название"}}}}
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	errs := make(chan error, 2)
	for id := uint(1); id <= 2; id++ {
		go func(id uint) {
			errs <- WithActivityCapture(db, spec, func(scoped *gorm.DB) error {
				ready <- struct{}{}
				<-start
				return scoped.Transaction(func(tx *gorm.DB) error {
					if err := tx.Exec("INSERT INTO samples(id,label) VALUES(?, 'создан')", id).Error; err != nil {
						return err
					}
					return SaveActivityChanges(tx, id)
				})
			})
		}(id)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case err := <-errs:
			close(start)
			t.Fatalf("capture setup: %v", err)
		}
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	var attributed int
	if err := db.Raw("SELECT count(*) FROM activity_changes WHERE object='Материал № ' || activity_log_id").Scan(&attributed).Error; err != nil || attributed != 2 {
		t.Fatalf("properly attributed: %d (%v)", attributed, err)
	}
}

func TestActivitySalaryApprovalPayment(t *testing.T) {
	db := activityTestDB(t)
	if err := db.Exec("CREATE TABLE salary_approvals (id INTEGER PRIMARY KEY, snapshot TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	snapshots := []string{
		"{", // Согласование создаётся до заполнения снимка.
		`{"accruals":[{"payment_kopecks":12345}],"total_payment_kopecks":99999,"private":"secret-A"}`,
		`{"accruals":[{"payment_kopecks":12345}],"total_payment_kopecks":11111,"private":"secret-B"}`,
		`{"accruals":[{"payment_kopecks":100},{"payment_kopecks":200}],"total_payment_kopecks":300}`,
		`{"total_payment_kopecks":0}`,
		`{"total_payment_kopecks":"secret-C"}`,
		`{"total_payment_kopecks":true}`,
		`{"total_payment_kopecks":9223372036854775808}`,
		`{"private":"secret-D"}`,
	}
	err := WithActivityCapture(db, ActivityTables(), func(scoped *gorm.DB) error {
		if err := scoped.Exec("INSERT INTO salary_approvals VALUES(1, ?)", snapshots[0]).Error; err != nil {
			return err
		}
		for _, snapshot := range snapshots[1:] {
			if err := scoped.Exec("UPDATE salary_approvals SET snapshot=? WHERE id=1", snapshot).Error; err != nil {
				return err
			}
		}
		return SaveActivityChanges(scoped, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Fields string }
	if err := db.Raw("SELECT fields FROM activity_changes ORDER BY rowid").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	want := [][2]string{{"", ""}, {"", "123,45 ₽"}, {"123,45 ₽", "3,00 ₽"}, {"3,00 ₽", "0,00 ₽"}, {"0,00 ₽", ""}}
	if len(rows) != len(want) {
		t.Fatalf("unexpected changes: %+v", rows)
	}
	for i, row := range rows {
		var fields []struct{ Label, Before, After string }
		if err := json.Unmarshal([]byte(row.Fields), &fields); err != nil || len(fields) != 1 ||
			fields[0].Label != "Согласованная выплата" || fields[0].Before != want[i][0] || fields[0].After != want[i][1] ||
			strings.Contains(row.Fields, "secret") {
			t.Fatalf("unexpected exposed fields for event %d: %s (%v)", i, row.Fields, err)
		}
	}
}

// --------- конец нового кода chat
