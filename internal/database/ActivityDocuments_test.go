// новый код chat: массовое создание и изменение источника акта в журнале.
package database

import (
	"strings"
	"testing"

	"gorm.io/gorm"
	"project/internal/models"
)

func TestWordActivityPrivacy(t *testing.T) {
	db := activityTestDB(t)
	if err := db.AutoMigrate(&models.WordDocument{}, &models.WordTemplate{}); err != nil {
		t.Fatal(err)
	}
	err := WithActivityCapture(db, ActivityTables(), func(tx *gorm.DB) error {
		for _, query := range []string{
			`INSERT INTO word_templates(name,word_id,actions) VALUES('Протокол',1,'{}')`,
			`UPDATE word_templates SET actions='{"secret":"private"}'`,
			`INSERT INTO word_documents(name,template,word_id,form_state,author_id) VALUES('Документ','Протокол',1,'secret',1)`,
			`UPDATE word_documents SET form_state='private'`,
			`UPDATE word_documents SET deleted_at=CURRENT_TIMESTAMP`,
		} {
			if err := tx.Exec(query).Error; err != nil {
				return err
			}
		}
		return SaveActivityChanges(tx, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	var changes []models.ActivityChange
	if err := db.Find(&changes).Error; err != nil || len(changes) != 5 {
		t.Fatalf("changes=%d err=%v", len(changes), err)
	}
	for _, change := range changes {
		if _, ok := PublicActivityChange(change); !ok {
			t.Errorf("missing change: %s %s", change.Object, change.Action)
		}
		for _, field := range change.Fields {
			for _, value := range []*string{field.Before, field.After} {
				if value != nil && (strings.Contains(*value, "secret") || strings.Contains(*value, "private")) {
					t.Fatal("document data leaked to journal")
				}
			}
		}
	}
}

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
