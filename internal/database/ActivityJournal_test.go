// --------- новый код chat: атомарность журнала и повторное использование соединения
package database

import (
	"errors"
	"path/filepath"
	"testing"

	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newJournalDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "journal.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	if err := db.AutoMigrate(&models.ActivityLog{}, &models.ActivityChange{}, &models.ExpenseCategory{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func assertJournalCounts(t *testing.T, db *gorm.DB, wantLogs, wantChanges int64) {
	t.Helper()
	var logs, changes int64
	if err := db.Model(&models.ActivityLog{}).Count(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.ActivityChange{}).Count(&changes).Error; err != nil {
		t.Fatal(err)
	}
	if logs != wantLogs || changes != wantChanges {
		t.Fatalf("journal counts = (%d, %d), want (%d, %d)", logs, changes, wantLogs, wantChanges)
	}
}

func TestActivityJournalCommitsWithChanges(t *testing.T) {
	db := newJournalDB(t)
	record := models.ActivityLog{UserID: 5, UserLogin: "author", Action: "update", Object: "Справочник"}
	err := WithActivityJournal(db, record, func(scoped *gorm.DB) bool {
		rollback := errors.New("rollback")
		err := scoped.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("INSERT INTO expense_categories(name,name_key) VALUES('Отказ','отказ')").Error; err != nil {
				return err
			}
			assertJournalCounts(t, tx, 1, 1)
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatalf("rollback: %v", err)
		}
		assertJournalCounts(t, scoped, 0, 0)
		if err := scoped.Exec("INSERT INTO expense_categories(name,name_key) VALUES('Склад','склад')").Error; err != nil {
			t.Fatal(err)
		}
		// Независимое соединение уже видит и изменение, и его историю
		// до возврата из HTTP-обработчика.
		assertJournalCounts(t, db, 1, 1)
		if err := scoped.Exec("UPDATE expense_categories SET name='Инструменты'").Error; err != nil {
			t.Fatal(err)
		}
		assertJournalCounts(t, db, 1, 2)
		var staged int
		if err := scoped.Raw("SELECT count(*) FROM temp._brm_audit_rows").Scan(&staged).Error; err != nil || staged != 0 {
			t.Fatalf("processed staging rows: %d (%v)", staged, err)
		}
		// Ошибка позднего этапа обработчика не стирает историю уже совершённых изменений.
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	var sameEvent int
	if err := db.Raw(`SELECT count(DISTINCT activity_log_id) FROM activity_changes
		JOIN activity_logs ON activity_logs.id=activity_log_id WHERE user_login='author'`).Scan(&sameEvent).Error; err != nil || sameEvent != 1 {
		t.Fatalf("events for both changes: %d (%v)", sameEvent, err)
	}
	for _, successful := range []bool{false, true} {
		if err := WithActivityJournal(db, record, func(*gorm.DB) bool { return successful }); err != nil {
			t.Fatal(err)
		}
	}
	assertJournalCounts(t, db, 2, 2)
}

func TestActivityJournalWriteErrorAndPanic(t *testing.T) {
	db := newJournalDB(t)
	pool, _ := db.DB()
	pool.SetMaxOpenConns(1)
	record := models.ActivityLog{UserID: 1, UserLogin: "author", Action: "create", Object: "Справочник"}
	if err := db.Exec(`CREATE TRIGGER reject_change BEFORE INSERT ON activity_changes
		BEGIN SELECT RAISE(ABORT,'journal write failed'); END`).Error; err != nil {
		t.Fatal(err)
	}
	err := WithActivityJournal(db, record, func(scoped *gorm.DB) bool {
		if err := scoped.Exec("INSERT INTO expense_categories(name,name_key) VALUES('Склад','склад')").Error; err == nil {
			t.Fatal("business write succeeded after journal failure")
		}
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	assertJournalCounts(t, db, 0, 0)
	var categories int64
	if err := db.Model(&models.ExpenseCategory{}).Count(&categories).Error; err != nil || categories != 0 {
		t.Fatalf("category persisted after journal failure: %d (%v)", categories, err)
	}
	if err := db.Exec("DROP TRIGGER reject_change").Error; err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recovered := recover(); recovered != "handler panic" {
				t.Fatalf("unexpected panic: %v", recovered)
			}
		}()
		_ = WithActivityJournal(db, record, func(*gorm.DB) bool { panic("handler panic") })
	}()
	var tempObjects int
	if err := db.Raw("SELECT count(*) FROM temp.sqlite_schema WHERE name IN ('_brm_activity_persist','_brm_activity_request')").Scan(&tempObjects).Error; err != nil || tempObjects != 0 {
		t.Fatalf("journal state after panic: %d (%v)", tempObjects, err)
	}
	if err := db.Exec("INSERT INTO expense_categories(name,name_key) VALUES('Фон','фон')").Error; err != nil {
		t.Fatal(err)
	}
	assertJournalCounts(t, db, 0, 0)
}

// --------- конец нового кода chat
