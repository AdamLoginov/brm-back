// новый код chat: состав общей книги и папок архива по сохранённым снимкам.
package service

import (
	"archive/zip"
	"bytes"
	"github.com/xuri/excelize/v2"
	"io"
	"project/internal/models"
	"strings"
	"testing"
)

// новый код chat: в старом файле должность в B37 имела размер 8 пт.
func TestOldStatementSignerFont(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	s := f.GetSheetName(0)
	for r := 14; r <= 31; r++ {
		cell, _ := excelize.CoordinatesToCellName(2, r)
		if err := f.SetCellStr(s, cell, "Работа"); err != nil {
			t.Fatal(err)
		}
	}
	id, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "Arial", Size: 8}})
	if err != nil {
		t.Fatal(err)
	}
	for _, cell := range []string{"B37", "F37"} {
		if err = f.SetCellStr(s, cell, "Подписант"); err != nil {
			t.Fatal(err)
		}
		if err = f.SetCellStyle(s, cell, cell, id); err != nil {
			t.Fatal(err)
		}
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := StatementDownloadBytes(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	got, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	checkSignerMerge(t, got, s, 37)
	for _, cell := range []string{"B37", "F37"} {
		id, err := got.GetCellStyle(s, cell)
		if err != nil {
			t.Fatal(err)
		}
		style, err := got.GetStyle(id)
		if err != nil || style.Font.Size != 9 || style.Font.Family != "Arial" {
			t.Fatal(cell, style, err)
		}
	}
}

// новый код chat: пользовательские номера и резервные подписи групп.
func TestStatementDownloadName(t *testing.T) {
	for _, tc := range []struct {
		doc    models.WorkStatementDocument
		suffix string
	}{
		{models.WorkStatementDocument{Number: 12, Kind: "position", PositionLabel: "170/7 · Насос", BlockName: "Блок 1"}, " № 12 поз. 170-7"},
		{models.WorkStatementDocument{Kind: "position", PositionLabel: "105 · Конвейер"}, " поз. 105"},
		{models.WorkStatementDocument{Number: 12, Kind: "block", BlockName: "3", WorkshopName: "Цех 2"}, " № 12 Блок 3"},
		{models.WorkStatementDocument{Number: 12, Kind: "shop", WorkshopName: "Цех 2"}, " № 12 Цех 2"},
	} {
		if got := statementDownloadName(tc.doc); got != "Ведомость объемов работ"+tc.suffix+".xlsx" {
			t.Fatal(got)
		}
	}
}

func TestSavedStatementExports(t *testing.T) {
	f := newWorkFixture(t)
	if err := f.db.AutoMigrate(&models.WorkStatementDocument{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, f.input()); err != nil {
		t.Fatal(err)
	}
	doc := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, SourceID: f.position.ID, Kind: "position"}
	if err := f.db.Model(&f.position).Update("number", "109/1").Error; err != nil {
		t.Fatal(err)
	}
	if err := SaveStatementDocument(f.db, &doc, false); err != nil {
		t.Fatal(err)
	}
	for _, shop := range []string{doc.WorkshopName, "Цех 2"} {
		other := doc
		other.ID = 0
		other.WorkshopName = shop
		other.BookID++
		if shop == "Цех 2" {
			other.BookID++
			other.Kind = "shop"
			other.PositionLabel = ""
		}
		if err := f.db.Create(&other).Error; err != nil {
			t.Fatal(err)
		}
	}
	data, err := ExportSavedStatements(f.db, f.a.ID, doc.WorkshopName, false)
	if err != nil {
		t.Fatal(err)
	}
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if strings.Join(file.GetSheetList(), ",") != "109-1,109-1 (2)" {
		t.Fatal(file.GetSheetList())
	}
	secondData, err := ExportSavedStatements(f.db, f.a.ID, "Цех 2", false)
	if err != nil {
		t.Fatal(err)
	}
	secondFile, err := excelize.OpenReader(bytes.NewReader(secondData))
	if err != nil {
		t.Fatal(err)
	}
	defer secondFile.Close()
	if strings.Join(secondFile.GetSheetList(), ",") != "Без позиции" {
		t.Fatal(secondFile.GetSheetList())
	}
	for _, sheet := range file.GetSheetList() {
		checkSignerMerge(t, file, sheet, 19) // две строки таблицы, затем блок подписей
		number, err := file.GetCellValue(sheet, "A15")
		if err != nil || number != "1.1" {
			t.Fatal(sheet, number, err)
		}
		found := false
		for _, n := range file.GetDefinedName() {
			if n.Name == "_xlnm.Print_Area" && n.Scope == sheet {
				found = true
			}
		}
		if !found {
			t.Fatal("missing print area", sheet)
		}
	}
	data, err = ExportSavedStatements(f.db, f.a.ID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	names := map[string]bool{} // новый код chat: файлы должны распаковываться без перезаписи
	for _, entry := range z.File {
		if names[entry.Name] {
			t.Fatal("Повтор имени", entry.Name)
		}
		names[entry.Name] = true
		folder, _, ok := strings.Cut(entry.Name, "/")
		if !ok {
			t.Fatal(entry.Name)
		}
		counts[folder]++
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(reader)
		reader.Close()
		if err != nil || !bytes.Equal(raw, doc.Workbook) {
			t.Fatal("snapshot mismatch", entry.Name, err)
		}
	}
	if counts[doc.WorkshopName] != 2 || counts["Цех 2"] != 1 {
		t.Fatal(counts)
	}
}
