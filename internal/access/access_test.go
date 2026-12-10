// --------- новый код chat: миграция, новые аккаунты, новые договоры и атомарность.
package access

import (
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

func fixture(t *testing.T) *gorm.DB {
	t.Helper()
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { sql.Close() })
	for _, q := range []string{"CREATE TABLE users(id INTEGER PRIMARY KEY,deleted_at datetime)", "CREATE TABLE agreements(id INTEGER PRIMARY KEY,deleted_at datetime)", "INSERT INTO users(id) VALUES(1),(2)", "INSERT INTO agreements(id) VALUES(10),(20)"} {
		if e = db.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	if e = Migrate(db); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestEmployeePermissionDefaults(t *testing.T) {
	db := fixture(t)
	var old Policy
	if err := db.First(&old, "user_id=?", 1).Error; err != nil || !old.ViewEmployees || !old.ViewEmployeeSalary {
		t.Fatal(old, err)
	}
	if err := db.Exec("INSERT INTO users(id) VALUES(3)").Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var fresh Policy
	if err := db.First(&fresh, "user_id=?", 3).Error; err != nil || fresh.ViewEmployees || fresh.ViewEmployeeSalary {
		t.Fatal(fresh, err)
	}
}
func TestMigrationAndNewPolicies(t *testing.T) {
	db := fixture(t)
	s, e := Load(db, 1)
	if e != nil || !s.Allows(10, "contacts") || !s.Allows(20, "work-orders") {
		t.Fatal(s, e)
	}
	input := Settings{DenyNew: true, Agreements: []AgreementSetting{{10, true, []string{"contacts"}}, {20, true, []string{"expenses"}}}}
	if e = Save(db, 1, input); e != nil {
		t.Fatal(e)
	}
	if e = Migrate(db); e != nil {
		t.Fatal(e)
	}
	s, _ = Load(db, 1)
	if s.Allows(10, "expenses") || s.Allows(20, "contacts") || !s.Allows(20, "expenses") {
		t.Fatal("migration restored revoked grants", s)
	}
	db.Exec("INSERT INTO users(id) VALUES(3)")
	s, _ = Load(db, 3)
	if len(s) != 0 {
		t.Fatal("new user open", s)
	}
	db.Exec("INSERT INTO agreements(id) VALUES(30)")
	s, _ = Load(db, 1)
	if s.Allows(30, "") {
		t.Fatal("deny new ignored")
	}
	s, _ = Load(db, 2)
	if !s.Allows(30, "documents") {
		t.Fatal("new agreement not granted")
	}
	s, _ = Load(db, 3)
	if s.Allows(30, "") {
		t.Fatal("new user default ignored")
	}
	input.DenyNew = false
	if e = Save(db, 1, input); e != nil {
		t.Fatal(e)
	}
	s, _ = Load(db, 1)
	if s.Allows(30, "") {
		t.Fatal("flag changed earlier agreement")
	}
	db.Exec("INSERT INTO agreements(id) VALUES(40)")
	s, _ = Load(db, 1)
	if !s.Allows(40, "documents") {
		t.Fatal("allow new ignored")
	}
	input.DenyNew = true
	if e = Save(db, 1, input); e != nil {
		t.Fatal(e)
	}
	s, _ = Load(db, 1)
	if !s.Allows(40, "documents") {
		t.Fatal("stale form removed new grant")
	}
	input.Agreements[1].Sections = []string{"invalid"}
	input.DenyNew = false
	if e = Save(db, 1, input); e == nil {
		t.Fatal("invalid section accepted")
	}
	var policy Policy
	db.First(&policy, "user_id=1")
	if !policy.DenyNew {
		t.Fatal("transaction partially saved")
	}
	s, _ = Load(db, 1)
	if !s.Allows(20, "expenses") {
		t.Fatal("transaction lost grants")
	}
}

// --------- конец нового кода chat
