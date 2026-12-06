// новый код chat: снимки нескольких месяцев, исключительность привязки и печать.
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

func TestTransferAct(t *testing.T) {
	f := newWorkFixture(t)
	if err := f.db.AutoMigrate(&models.CompletedWorkAct{}, &models.TransferAct{}, &models.TransferActLink{}, &models.TransferSignerSettings{}); err != nil {
		t.Fatal(err)
	}
	var ids []uint
	for i, rate := range []int64{10000, 10000, 20000} {
		a := models.CompletedWorkAct{AgreementID: f.a.ID, Number: "17", Period: []string{"2026-09", "2026-10", "2026-11"}[i], Version: 1, Snapshot: models.ActSnapshot{Rate: rate, Hours: 100, Labor: rate}}
		if i == 0 {
			a.Snapshot.ContractorMaterials = 82000
		} // новый код chat: материалы из первого выбранного акта
		if err := f.db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
		ids = append(ids, a.ID)
	}
	// новый код chat: подпись выбирается сервером при создании и сохраняется в снимке.
	settings := models.TransferSignerSettings{AgreementID: f.a.ID, CustomerSigner: "Заказчик", ContractorSigner: "Исполнитель"}
	if err := f.db.Create(&settings).Error; err != nil {
		t.Fatal(err)
	}
	in := TransferInput{Number: 4, Period: "2026-10", Date: "2026-10-31", Acts: ids, TransferFields: models.TransferFields{Materials: 123, WorkDescription: "Ремонт"}}
	d, err := SaveTransfer(f.db, f.a.ID, 0, in, false)
	if err != nil {
		t.Fatal(err)
	}
	if d.Total != 122000 || d.VAT != 22000 || d.Count != 3 || d.Words != "Одна тысяча двести двадцать рублей 00 копеек" {
		t.Fatal(d)
	}
	if _, err = SaveTransfer(f.db, f.a.ID, 0, in, false); err == nil {
		t.Fatal("повтор номера")
	}
	in.Number = 5
	if _, err = SaveTransfer(f.db, f.a.ID, 0, in, false); err == nil {
		t.Fatal("повтор привязки")
	}
	excel, err := TransferExcel(d)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(excel))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	// новый код chat: выгрузка пересчитывает ту же строку, что видна в предпросмотре.
	formula, err := book.GetCellFormula(book.GetSheetName(0), "AD17")
	value, calcErr := book.CalcCellValue(book.GetSheetName(0), "AD17", excelize.Options{RawCellValue: true})
	if err != nil || calcErr != nil || formula != "ROUND(U17*Z17,2)" || value != "200" || len(d.WorkRows) != 2 || d.WorkRows[0].Labor != 20000 {
		t.Fatal(formula, value, d.WorkRows, err, calcErr)
	}
	for cell, want := range map[string]string{"B7": "Акт выполненных работ № 4 от 31.10.2026 г.", "D17": "Ремонт за октябрь 2026 г.", "U17": "2", "B19": "3", "D19": "Материалы подрядчика за октябрь 2026 г.", "AD19": "820", "AD20": "1220", "AD21": "220", "U34": "Заказчик", "B32": "ИСПОЛНИТЕЛЬ"} {
		got, err := book.GetCellValue(book.GetSheetName(0), cell, excelize.Options{RawCellValue: true})
		if err != nil || got != want {
			t.Fatalf("%s: %q, нужно %q: %v", cell, got, want, err)
		}
	}
	settings.CustomerSigner = "Новый заказчик"
	settings.ContractorSigner = ""
	if err = f.db.Save(&settings).Error; err != nil {
		t.Fatal(err)
	}
	var source models.CompletedWorkAct
	if err = f.db.First(&source, ids[0]).Error; err != nil {
		t.Fatal(err)
	}
	source.Version++
	source.Snapshot.Hours++ // новый код chat: изменение часов повышает стоимость работ на рубль
	if err = f.db.Save(&source).Error; err != nil {
		t.Fatal(err)
	}
	saved, err := ReadTransfer(f.db, f.a.ID, d.ID)
	if err != nil || !saved.Changed || saved.Total != d.Total {
		t.Fatal(saved, err)
	}
	updated, err := SaveTransfer(f.db, f.a.ID, d.ID, TransferInput{Version: d.Version}, true)
	if err != nil || updated.Total != 122100 || updated.Materials != 82000 || updated.CustomerSigner != "Заказчик" || updated.ContractorSigner != "Исполнитель" {
		t.Fatal(updated, err)
	}
	in.Version = updated.Version
	in.Acts = ids[1:]
	in.Materials = 0
	without, err := SaveTransfer(f.db, f.a.ID, d.ID, in, false)
	if err != nil {
		t.Fatal(err)
	}
	// новый код chat: две ставки, нулевые материалы, итоги и подписи сдвинуты на строку.
	raw, err := TransferExcel(without)
	if err != nil {
		t.Fatal(err)
	}
	noMaterials, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer noMaterials.Close()
	for cell, want := range map[string]string{"B18": "2", "AC19": "Итого:", "AD19": "300", "U33": "Заказчик"} {
		got, err := noMaterials.GetCellValue(noMaterials.GetSheetName(0), cell, excelize.Options{RawCellValue: true})
		if err != nil || got != want {
			t.Fatalf("%s: %q, нужно %q: %v", cell, got, want, err)
		}
	}
	for _, data := range [][]byte{excel, raw} {
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range archive.File {
			if part.Name == "xl/calcChain.xml" {
				t.Fatal("Устаревшая цепочка вычислений в файле")
			}
			if part.Name != "xl/_rels/workbook.xml.rels" && part.Name != "[Content_Types].xml" {
				continue
			}
			reader, err := part.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, err := io.ReadAll(reader)
			reader.Close()
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(content), "calcChain") {
				t.Fatal("Ссылка на цепочку вычислений в", part.Name)
			}
		}
	}
	in.Acts = ids[:1]
	in.Number = 6
	if next, e := SaveTransfer(f.db, f.a.ID, 0, in, false); e != nil || next.CustomerSigner != "Новый заказчик" || next.ContractorSigner != "" {
		t.Fatal(next, e)
	}
	if err = DeleteTransfer(f.db, f.a.ID, d.ID); err != nil {
		t.Fatal(err)
	}
	in.Acts = ids[1:]
	in.Number = 5
	if _, err = SaveTransfer(f.db, f.a.ID, 0, in, false); err != nil {
		t.Fatal(err)
	}
}

// новый код chat: округление после сложения часов, прежняя сумма источника не участвует.
func TestTransferGroupedFractionalHours(t *testing.T) {
	d := models.TransferAct{Sources: []models.TransferSource{
		{Rate: 263241, Hours: 50, Labor: 1}, {Rate: 263241, Hours: 50, Labor: 1}, {Rate: 10001, Hours: 50},
	}}
	if err := CalculateTransferWork(&d); err != nil || d.Labor != 268242 || d.Total != 268242 || d.WorkRows[1].Labor != 5001 {
		t.Fatal(d, err)
	}
}
