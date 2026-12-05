// новый код chat: массовое создание и изменение источника акта в журнале.
package database

import (
	"strings"
	"testing"

	"gorm.io/gorm"
	"project/internal/models"
)

func TestDocumentActivityCapture(t *testing.T) {
	db := activityTestDB(t)
	if err := db.AutoMigrate(&models.WorkStatementDocument{}, &models.CompletedWorkAct{}, &models.TransferAct{}, &models.ActSignerSettings{}, &models.TransferSignerSettings{}); err != nil {
		t.Fatal(err)
	}
	err := WithActivityCapture(db, ActivityTables(), func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO work_statement_documents(number,agreement_id,source_id) VALUES(12,1,1),(15,1,2)`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO completed_work_acts(number,snapshot) VALUES('20','{"sections":[{"document_id":1,"name":"Цех","works":["Монтаж"],"hours":250}]}')`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE completed_work_acts SET snapshot=json_set(snapshot,'$.sections[0].document_id',2)`).Error; err != nil {
			return err
		}
		return SaveActivityChanges(tx, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	var changes []struct{ Object, Fields string }
	if err := db.Raw("SELECT object,fields FROM activity_changes ORDER BY rowid").Scan(&changes).Error; err != nil {
		t.Fatal(err)
	}
	if len(changes) != 4 || !strings.Contains(changes[0].Object, "12") || !strings.Contains(changes[1].Object, "15") || !strings.Contains(changes[2].Fields, "Монтаж") || !strings.Contains(changes[3].Fields, "№ 12") || !strings.Contains(changes[3].Fields, "№ 15") || strings.Contains(changes[3].Fields, "document_id") {
		t.Fatal(changes)
	}
}
