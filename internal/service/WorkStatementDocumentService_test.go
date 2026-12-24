// новый код chat: снимок ведомости сохраняется до явного обновления.
package service

import (
	"bytes"
	"encoding/json"
	"github.com/xuri/excelize/v2"
	"project/internal/models"
	"reflect"
	"strings"
	"testing"
)

func checkHoursFont(t *testing.T, f *excelize.File, sheet string) {
	t.Helper()
	id, err := f.GetCellStyle(sheet, "F14")
	if err != nil {
		t.Fatal(err)
	}
	style, err := f.GetStyle(id)
	if err != nil || style.Font == nil || style.Font.Family != "Arial" || style.Font.Size != 8 || style.Font.Bold {
		t.Fatalf("expected regular Arial 8 in F14, style=%+v err=%v", style, err)
	}
	if style.Alignment == nil || style.Alignment.Horizontal != "center" || style.Alignment.Vertical != "center" {
		t.Fatalf("expected centered hours in F14, alignment=%+v", style.Alignment)
	}
}

func TestLegacyStatementHoursDownload(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	for cell, value := range map[string]string{
		"F12": "Примечание", "A14": "1", "B14": "Вырезка футеровки", "E14": "63,5 чел. час",
		"A15": "1.1", "B15": "Кабель", "F15": "Материалы заказчика",
	} {
		if err := f.SetCellStr(sheet, cell, value); err != nil {
			t.Fatal(err)
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := StatementDownloadBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	out, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	rows, err := out.GetRows(sheet)
	if err != nil || rows[11][5] != statementHoursHeader || rows[13][4] != "" || rows[13][5] != "63.5" || rows[14][5] != "Материалы заказчика" {
		t.Fatalf("unexpected rows %v: %v", rows, err)
	}
	checkHoursFont(t, out, sheet)
	kind, err := out.GetCellType(sheet, "F14")
	if err != nil || (kind != excelize.CellTypeNumber && kind != excelize.CellTypeUnset) {
		t.Fatalf("expected numeric hours: %v, %v", kind, err)
	}
	data, _ := json.Marshal(rows)
	stats, err := StatementStatistics(string(data))
	if err != nil || stats.Hours != 63.5 || stats.Materials != 1 {
		t.Fatalf("stats %v: %v", stats, err)
	}
}

// новый код chat: одинаковый материал в разных работах учитывается один раз.
func TestStatementStatistics(t *testing.T) {
	rows := make([][]string, 13)
	rows = append(rows, []string{"1", "Монтаж", "", "", "11,5 чел. час"}, []string{"1.1", "Труба  108"}, []string{"2", "Демонтаж", "", "", "3 чел. час"}, []string{"2.1", " труба 108 "}, []string{"2.2", "Кабель"}, []string{"3", "Осмотр"}, nil, []string{"", "Подпись"})
	sheet, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := StatementStatistics(string(sheet))
	if err != nil || stats.Hours != 14.5 || stats.Works != 3 || stats.Materials != 2 {
		t.Fatal(stats, err)
	}
}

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
	// новый код chat: номер 16 уже занят, а исходная работа изменилась после сохранения.
	if err := RenumberStatement(f.db, f.a.ID, doc.ID, 16); err != nil {
		t.Fatal(err)
	}
	var renamed models.WorkStatementDocument
	if err := f.db.First(&renamed, doc.ID).Error; err != nil {
		t.Fatal(err)
	}
	before, err := excelize.OpenReader(bytes.NewReader(doc.Workbook))
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close()
	after, err := excelize.OpenReader(bytes.NewReader(renamed.Workbook))
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	original, err := before.GetRows(before.GetSheetName(0))
	if err != nil {
		t.Fatal(err)
	}
	actual, err := after.GetRows(after.GetSheetName(0))
	if err != nil {
		t.Fatal(err)
	}
	original[8][0] = numberedStatementTitle(original[8][0], 16)
	if !reflect.DeepEqual(original, actual) {
		t.Fatal("при перенумерации изменилось содержимое Excel")
	}
	conflict := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, SourceID: f.position.BlockID, Kind: "block", Number: 16}
	if err := SaveStatementDocument(f.db, &conflict, false); err == nil {
		t.Fatal("создан дубликат номера")
	}
	for _, want := range []int{2, 0} {
		result, err := CreateBookStatements(f.db, f.a.ID, f.book.ID, 15)
		if err != nil || result.Created != want || result.Existing != 3-want {
			t.Fatal(result, err)
		}
	}
	var same models.WorkStatementDocument
	var numbered []models.WorkStatementDocument
	if err := f.db.Where("id <> ?", doc.ID).Order("id").Find(&numbered).Error; err != nil || len(numbered) != 2 {
		t.Fatal(len(numbered), err)
	}
	for i, d := range numbered {
		if err := RenumberStatement(f.db, f.a.ID, d.ID, 16); err == nil {
			t.Fatal("назначен занятый номер")
		}
		if d.Number != uint(15+2*i) {
			t.Fatal(d.Number)
		}
		if err := SaveStatementDocument(f.db, &d, true); err != nil {
			t.Fatal(err)
		}
		expected := numberedStatementTitle("ВЕДОМОСТЬ ОБЪЕМОВ РАБОТ от 29.02.2028г.", uint(15+2*i))
		if !strings.Contains(d.Sheet, expected) || !strings.HasPrefix(d.Title, expected) {
			t.Fatal(d.Title)
		}
	}
	if err := f.db.First(&same, doc.ID).Error; err != nil || !bytes.Equal(same.Workbook, renamed.Workbook) {
		t.Fatal("original document changed", err)
	}
}
