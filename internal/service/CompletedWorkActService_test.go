// новый код chat: сверяем снимок ведомости, суммы и формулы итогового файла.
package service

import (
	"bytes"
	"github.com/xuri/excelize/v2"
	"project/internal/models"
	"testing"
)

func TestCompletedWorkAct(t *testing.T) {
	f := newWorkFixture(t)
	if err := f.db.AutoMigrate(&models.ActSignerSettings{}, &models.CompletedWorkAct{}, &models.WorkStatementDocument{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, f.input()); err != nil {
		t.Fatal(err)
	}
	doc := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, SourceID: f.position.ID, Kind: "position"}
	if err := SaveStatementDocument(f.db, &doc, false); err != nil {
		t.Fatal(err)
	}
	in := ActInput{Number: "24", Period: "2028-02", From: "2028-02-01", To: "2028-02-29", Date: "2028-02-29", Rate: 263241, Documents: []uint{doc.ID}}
	act, err := MakeCompletedAct(f.db, f.a.ID, 0, in, true)
	if err != nil {
		t.Fatal(err)
	}
	if act.Snapshot.Hours != 1200 || len(act.Snapshot.Materials) != 1 || act.Snapshot.Materials[0].Quantity != 80125 {
		t.Fatal(act.Snapshot)
	}
	price := int64(10000)
	in.Prices = map[string]*int64{act.Snapshot.Materials[0].Key: &price}
	in.Version = act.Version
	if err = f.db.Delete(&doc).Error; err != nil {
		t.Fatal(err)
	}
	act, err = MakeCompletedAct(f.db, f.a.ID, act.ID, in, true)
	if err != nil {
		t.Fatal(err)
	}
	if act.Snapshot.Labor != 3158892 || act.Snapshot.MaterialTotal != 801250 {
		t.Fatal(act.Snapshot)
	}
	raw, err := CompletedActExcel(act)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	value, err := book.CalcCellValue(book.GetSheetName(0), "D29", excelize.Options{RawCellValue: true})
	if err != nil || value != "39601.42" {
		t.Fatal(value, err)
	}
}
