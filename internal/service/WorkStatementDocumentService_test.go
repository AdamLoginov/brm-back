// новый код chat: снимок ведомости сохраняется до явного обновления.
package service

import (
	"bytes"
	"github.com/xuri/excelize/v2"
	"project/internal/models"
	"strings"
	"testing"
)

func TestSavedStatementDocument(t *testing.T) {
	f := newWorkFixture(t)
	if err := f.db.AutoMigrate(&models.WorkStatementDocument{}); err != nil {
		t.Fatal(err)
	}
	input := f.input()
	loose := input.Tasks[0]
	loose.PositionID = 0
	loose.Materials = nil
	loose.Name = "Работа цеха"
	input.Tasks = append(input.Tasks, loose)
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, input); err != nil {
		t.Fatal(err)
	}
	source := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, Kind: "position", SourceID: f.position.ID}
	doc := source
	if err := SaveStatementDocument(f.db, &doc, false); err != nil {
		t.Fatal(err)
	}
	original := doc.Workbook
	expectStatus := func(want string) {
		t.Helper()
		got, err := StatementSourceStatus(f.db, &doc)
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	expectStatus("current")
	if err := f.db.Model(&models.WorkOrderTask{}).Where("position_id = ?", f.position.ID).Update("name", "Обновлённая работа").Error; err != nil {
		t.Fatal(err)
	}
	expectStatus("changed")
	duplicate := source
	if err := SaveStatementDocument(f.db, &duplicate, false); err != nil || duplicate.ID != doc.ID {
		t.Fatal(duplicate.ID, err)
	}
	if err := f.db.First(&doc, doc.ID).Error; err != nil || !bytes.Equal(original, doc.Workbook) {
		t.Fatal("snapshot changed", err)
	}
	if err := SaveStatementDocument(f.db, &doc, true); err != nil {
		t.Fatal(err)
	}
	expectStatus("current")
	file, err := excelize.OpenReader(bytes.NewReader(doc.Workbook))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	name, err := file.GetCellValue(file.GetSheetName(0), "B14")
	if err != nil || name != "Обновлённая работа" {
		t.Fatal(name, err)
	}
	shop := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, Kind: "shop", SourceID: f.shop.ID}
	if err := SaveStatementDocument(f.db, &shop, false); err != nil || !strings.Contains(shop.Sheet, loose.Name) || strings.Contains(shop.Sheet, name) {
		t.Fatal("shop selection", err)
	}
	// новый код chat: массовое обновление затрагивает только изменившиеся документы.
	if err := f.db.Model(&models.WorkOrderTask{}).Where("position_id = ?", f.position.ID).Update("name", "Исправлено").Error; err != nil {
		t.Fatal(err)
	}
	list, updated, err := ListStatementSources(f.db, f.a.ID, false)
	if err != nil || len(list) != 2 || updated != 0 || list[1].Status != "changed" || list[1].WorkshopName != f.shop.Name || list[1].Period != "2028-02" {
		t.Fatal(list, updated, err)
	}
	for _, want := range []int{1, 0} {
		list, updated, err = ListStatementSources(f.db, f.a.ID, true)
		if err != nil || updated != want || list[1].Status != "current" {
			t.Fatal(updated, err)
		}
	}
	shop.ID = 0
	shop.SourceID = f.other.ID
	if err := SaveStatementDocument(f.db, &shop, false); err == nil {
		t.Fatal("empty workshop accepted")
	}
}

// новый код chat: повторный запуск и пропуск уже сохранённого снимка.
func TestCreateBookStatements(t *testing.T) {
	f := newWorkFixture(t)
	if err := f.db.AutoMigrate(&models.WorkStatementDocument{}); err != nil {
		t.Fatal(err)
	}
	in := f.input()
	block := in.Tasks[0]
	block.PositionID = 0
	block.BlockID = f.position.BlockID
	block.Materials = nil
	shop := block
	shop.BlockID = 0
	in.Tasks = append(in.Tasks, block, shop, shop)
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	doc := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, SourceID: f.position.ID, Kind: "position"}
	if err := SaveStatementDocument(f.db, &doc, false); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&models.WorkOrderTask{}).Where("position_id = ?", f.position.ID).Update("name", "Исправлено").Error; err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{2, 0} {
		result, err := CreateBookStatements(f.db, f.a.ID, f.book.ID)
		if err != nil || result.Created != want || result.Existing != 3-want {
			t.Fatal(result, err)
		}
	}
	var same models.WorkStatementDocument
	if err := f.db.First(&same, doc.ID).Error; err != nil || !bytes.Equal(same.Workbook, doc.Workbook) {
		t.Fatal("original document changed", err)
	}
}
