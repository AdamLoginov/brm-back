// новый код chat: BRM-2, миграция без эвристик и гонка назначений.
package database

import (
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"path/filepath"
	"sync"
	"testing"
)

func TestAgreementOfficeMigrationAndConcurrency(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "office.db")+"?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	defer sql.Close()
	for _, query := range []string{"CREATE TABLE agreements(id INTEGER PRIMARY KEY,name TEXT,deleted_at datetime)", "INSERT INTO agreements(id,name) VALUES(1,'Офис'),(2,'Второй')"} {
		if err = db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = MigrateAgreementOffice(db); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Table("agreements").Where("is_office=1").Count(&count)
	if count != 0 {
		t.Fatal("migration assigned office by name")
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, id := range []int{1, 2} {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			results <- db.Exec("UPDATE agreements SET is_office=1 WHERE id=?", id).Error
		}(id)
	}
	close(start)
	wg.Wait()
	close(results)
	successes := 0
	for result := range results {
		if result == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful concurrent assignments: %d", successes)
	}
	if err = MigrateAgreementOffice(db); err != nil {
		t.Fatal(err)
	}
	db.Table("agreements").Where("is_office=1").Count(&count)
	if count != 1 {
		t.Fatal("repeat migration reset office")
	}
	if err = db.Exec("UPDATE agreements SET is_office=0").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("UPDATE agreements SET is_office=1 WHERE id=2").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO agreements(id,name) VALUES(3,'Новый')").Error; err != nil {
		t.Fatal(err)
	}
	var flag bool
	db.Table("agreements").Select("is_office").Where("id=3").Scan(&flag)
	if flag {
		t.Fatal(fmt.Sprint("new default office", flag))
	}
}
