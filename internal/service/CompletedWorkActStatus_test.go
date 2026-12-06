// новый код chat: изменения книги становятся видны акту после сохранения ведомости.
package service

import (
	"project/internal/models"
	"testing"
)

func TestCompletedActStatusFromSavedStatement(t *testing.T) {
	f := newWorkFixture(t)
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(f.db.AutoMigrate(&models.WorkStatementDocument{}, &models.CompletedWorkAct{}))
	_, _, err := SaveWorkShift(f.db, f.a.ID, 0, f.input())
	check(err)
	doc := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, SourceID: f.position.ID, Kind: "position", Number: 11}
	check(SaveStatementDocument(f.db, &doc, false))
	act, err := MakeCompletedAct(f.db, f.a.ID, 0, ActInput{Number: "22", Period: "2028-02", From: "2028-02-01", To: "2028-02-29", Date: "2028-02-29", Rate: 10000, Documents: []uint{doc.ID}}, true)
	check(err)
	legacy := act
	legacy.ID = 0
	legacy.Snapshot.Sections[0].SourceHash = ""
	check(f.db.Create(&legacy).Error)
	check(f.db.Model(&models.WorkOrderTask{}).Where("position_id=?", f.position.ID).Update("hours_hundredths", 600).Error)
	changes, err := CompletedActChanges(f.db, f.a.ID, 0)
	check(err)
	if len(changes) != 0 {
		t.Fatal("Книга изменила статус акта до обновления ведомости", changes)
	}
	check(SaveStatementDocument(f.db, &doc, true))
	changes, err = CompletedActChanges(f.db, f.a.ID, 0)
	check(err)
	if len(changes[act.ID]) != 1 || len(changes[legacy.ID]) != 1 {
		t.Fatal(changes)
	}
}
