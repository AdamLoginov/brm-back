// --------- новый код chat: сводка всех позиций, точные суммы и пропуски
package service

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"project/internal/models"
)

// новый код chat: учтённые строки исключаются из обеих выгрузок до расчёта итогов.
func TestWorkPositionExcelAccounted(t *testing.T) {
	f := newWorkFixture(t)
	in := f.input()
	in.Tasks[0].Materials[0].Quantity = "1"
	marked := in.Tasks[0]
	marked.Accounted = true
	onlyAccounted := marked
	onlyAccounted.PositionID = 0
	onlyAccounted.Name = "Только учтённая"
	in.Tasks = append(in.Tasks, marked, onlyAccounted)
	shift, _, err := SaveWorkShift(f.db, f.a.ID, 0, in)
	if err != nil {
		t.Fatal(err)
	}
	book, err := LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil || !book.Shifts[0].Tasks[1].Accounted {
		t.Fatal("flag not saved", err)
	}
	balance, err := WarehouseBalance(f.db, f.material.ID)
	if err != nil || balance != 97125 {
		t.Fatal("stock changed by flag", balance, err)
	}
	for _, periods := range [][]PositionExcelPeriod{nil, {{"2028-02-01", "2028-02-15"}, {"2028-02-16", "2028-02-29"}}} {
		file, err := BuildWorkOrderPositionExcel(f.db, f.a.ID, f.book.ID, periods...)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		// новый код chat: блок без выгружаемых работ не получает лист.
		if sheets := file.GetSheetList(); len(sheets) != 1 || sheets[0] != "Блок" {
			t.Fatal("unexpected sheets for accounted works", sheets)
		}
		rows, err := file.GetRows("Блок")
		if err != nil {
			t.Fatal(err)
		}
		// новый код chat: пропускаем пустые позиции и периоды, оставляем заголовок позиции и работу.
		if len(rows) != 3 || len(rows[1]) != 1 || !strings.HasPrefix(rows[1][0], "Позиция № 1013") {
			t.Fatal("unexpected position or empty period section", rows)
		}
		row := rows[2]
		if len(row) != 7 || row[1] != "Монтаж" || row[3] != "2.50" || row[4] != "12.00" || !strings.HasSuffix(row[5], " — 1,000 м") {
			t.Fatal("unexpected work, hours, volume or materials", row)
		}
	}
	in.Version = shift.Version
	in.Tasks[1].Accounted = false
	if _, _, err := SaveWorkShift(f.db, f.a.ID, shift.ID, in); err != nil {
		t.Fatal(err)
	}
	book, _ = LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if book.Shifts[0].Tasks[1].Accounted {
		t.Fatal("flag not cleared")
	}
}

func TestWorkPositionExcel(t *testing.T) {
	f := newWorkFixture(t)
	in := f.input()
	in.Tasks[0].Materials[0].Quantity = "1.125"
	second := in.Tasks[0]
	second.Name = " монтаж "
	second.Quantity = ""
	second.Hours = ""
	second.Materials = []WorkMaterialInput{{MaterialID: f.material.ID, Quantity: "2.250"}}
	otherUnit := second
	otherUnit.UnitID = 0
	otherUnit.Materials = nil
	noPosition := otherUnit
	noPosition.PositionID = 0
	noPosition.BlockID = f.position.BlockID // новый код chat: раздел «Без позиции» внутри своего блока
	noPosition.Name = "Без привязки"
	zeroHours := noPosition
	zeroHours.Name = "Нулевые часы"
	zeroHours.Hours = "0"
	in.Tasks = append(in.Tasks, second, otherUnit, noPosition, zeroHours)
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	file, err := BuildWorkOrderPositionExcel(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	buffer, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	opened, err := excelize.OpenReader(bytes.NewReader(buffer.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	rows, err := opened.GetRows("Блок")
	if err != nil {
		t.Fatal(err)
	}
	found, unassigned, foundEmpty, foundZero := false, false, false, false
	// новый код chat: период завершает каждую строку отчёта.
	if len(rows) == 0 || strings.Join(rows[0], "|") != "№|Наименование работы|Ед.|Объём|Чел.-ч|Материалы|Даты" {
		t.Fatal("missing column headings", rows)
	}
	for index, row := range rows {
		if len(row) > 0 && strings.HasPrefix(row[0], "Позиция ") && row[0] != "Позиция № 1013 Объект / Блок / Цех 1" {
			t.Fatal("wrong section title", row[0])
		} // новый код chat
		if strings.Contains(strings.Join(row, " "), "Итого по позиции") {
			t.Fatal("unexpected totals")
		}
		if len(row) > 0 && row[0] == "Без позиции" {
			unassigned = true
		}
		if index == 0 || len(row) < 2 {
			continue
		}
		if len(row) != 7 || !strings.HasPrefix(row[6], "01.02 с1-") {
			t.Fatal("wrong month on exported work", row)
		}
		checkPositionExcelFill(t, opened, "Блок", 7, index+1, "")
		if row[1] == "Без привязки" {
			foundEmpty = true
			for column := 3; column <= 5; column++ {
				if row[column-1] != "" {
					t.Fatalf("expected empty value in column %d: %v", column, row)
				}
				checkPositionExcelFill(t, opened, "Блок", column, index+1, "E1F2FF")
			}
		}
		if row[1] == "Нулевые часы" {
			foundZero = true
			if row[4] != "0.00" {
				t.Fatal("explicit zero hours must remain numeric", row)
			}
			checkPositionExcelFill(t, opened, "Блок", 5, index+1, "")
		}
		if row[1] != "Монтаж" || row[2] != "м" {
			continue
		}
		found = true
		if row[3] != "2.50" || row[4] != "12.00" || !strings.Contains(row[5], "3,375") {
			t.Fatal("wrong sums", row)
		}
		for _, column := range []int{4, 5} {
			cell, _ := excelize.CoordinatesToCellName(column, index+1)
			styleID, err := opened.GetCellStyle("Блок", cell)
			if err != nil {
				t.Fatal(err)
			}
			style, err := opened.GetStyle(styleID)
			if err != nil || style.Font == nil || style.Font.Color != "000000" || len(style.Border) != 4 || len(style.Fill.Color) > 0 {
				t.Fatal("expected filled totals with black text, borders and no highlight", style, err)
			}
		}
	}
	if !found || !unassigned || !foundEmpty || !foundZero {
		t.Fatal("missing grouped, unassigned or zero-hour work", rows)
	}
	if _, err := BuildWorkOrderPositionExcel(f.db, f.a.ID+999, f.book.ID); err == nil {
		t.Fatal("foreign agreement book exported")
	}
}

// новый код chat: в сравнении суммы считаются в границах каждого периода.
func TestWorkPositionExcelPeriods(t *testing.T) {
	f := newWorkFixture(t)
	book, err := LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range []int{0, 1, 9, 28} {
		in := f.input()
		in.DayID = book.Days[index].ID
		if index == 1 {
			in.Number = 2
		}
		in.Tasks[0].Materials[0].Quantity = "1.125"
		if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
			t.Fatal(err)
		}
	}
	first := PositionExcelPeriod{"2028-02-01", "2028-02-02"}
	second := PositionExcelPeriod{"2028-02-29", "2028-02-29"}
	single, err := BuildWorkOrderPositionExcel(f.db, f.a.ID, f.book.ID, PositionExcelPeriod{"2028-02-02", "2028-02-10"})
	if err != nil {
		t.Fatal(err)
	}
	defer single.Close()
	selected, err := single.GetRows("Блок")
	if err != nil || len(selected) != 3 || len(selected[2]) != 7 ||
		strings.Join(selected[2][1:5], "|") != "Монтаж|м|5.00|24.00" ||
		!strings.HasSuffix(selected[2][5], " — 2,250 м") || selected[2][6] != "02.02 с2-2,5; 10.02 с1-2,5" {
		t.Fatal("Неверные данные за выбранный период", selected, err)
	}
	file, err := BuildWorkOrderPositionExcel(f.db, f.a.ID, f.book.ID, first, second)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := file.GetRows("Блок")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || len(rows[1]) != 1 || !strings.HasPrefix(rows[1][0], "Позиция № 1013") {
		t.Fatal("unexpected position or period sections", rows)
	}
	for i, want := range []struct{ work, materialQuantity, dates, fill string }{
		{"Монтаж|м|5.00|24.00", "2,250 м", "01.02 с1-2,5; 02.02 с2-2,5", ""},
		{"Монтаж|м|2.50|12.00", "1,125 м", "29.02 с1-2,5", "FFFF00"},
	} {
		row := rows[2+i]
		if len(row) != 7 || strings.Join(row[1:5], "|") != want.work || row[6] != want.dates ||
			!strings.HasPrefix(row[5], "Кабель") || !strings.HasSuffix(row[5], " — "+want.materialQuantity) {
			t.Errorf("unexpected work or material totals in period %d: %v", i+1, row)
		}
		for column := 1; column <= 6; column++ {
			checkPositionExcelFill(t, file, "Блок", column, 3+i, "")
		}
		checkPositionExcelFill(t, file, "Блок", 7, 3+i, want.fill)
		cell, _ := excelize.CoordinatesToCellName(7, 3+i)
		id, _ := file.GetCellStyle("Блок", cell)
		style, err := file.GetStyle(id)
		if err != nil || style.Font == nil || style.Font.Family != "Calibri" || style.Font.Size != 9 {
			t.Fatal("Ожидался Calibri 9", cell, err)
		}
	}
	for _, invalid := range []PositionExcelPeriod{
		{"2028-02-02", "2028-02-03"}, {"2028-02-04", "2028-02-03"},
		{"2028-02-29", "2028-03-01"}, {"", "2028-02-10"}, {"2028-02-30", "2028-02-30"},
	} {
		if err := validatePositionPeriods([]PositionExcelPeriod{first, invalid}, book); err == nil {
			t.Errorf("invalid range accepted: %+v", invalid)
		}
	}
}

// новый код chat: раздельные листы по ID блока, включая одноимённые блоки разных цехов.
func TestWorkPositionExcelBlockSheets(t *testing.T) {
	f := newWorkFixture(t)
	empty, err := BuildWorkOrderPositionExcel(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	if sheets := empty.GetSheetList(); len(sheets) != 1 || sheets[0] != "Работы по позициям" {
		t.Fatal("unexpected empty workbook", sheets)
	}
	title := "Цех/[подготовка]: " + strings.Repeat("монтаж ", 6)
	workshopQuantity := []string{"2", "5"}
	secondQuantity := []string{"3", "8"}
	book, err := LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, shop := range []models.AgreementWorkshop{f.shop, f.other} {
		block := models.AgreementWorkBlock{AgreementID: f.a.ID, WorkshopID: shop.ID, Name: title, NameKey: strings.ToLower(title)}
		if err := f.db.Create(&block).Error; err != nil {
			t.Fatal(err)
		}
		in := f.input()
		in.WorkshopID = shop.ID
		in.Tasks = []WorkTaskInput{{BlockID: block.ID, Name: shop.Name}}
		// новый код chat: одну и ту же работу без блока каждый цех выгружает отдельно.
		in.Tasks = append(in.Tasks, WorkTaskInput{Name: "Без привязки", Quantity: workshopQuantity[i]})
		if i == 0 {
			in.Tasks = append(in.Tasks, WorkTaskInput{PositionID: f.position.ID, Name: "Монтаж позиции"})
		} else {
			sameNameAsWorkshop := models.AgreementWorkBlock{AgreementID: f.a.ID, WorkshopID: shop.ID, Name: f.shop.Name, NameKey: strings.ToLower(f.shop.Name)}
			if err := f.db.Create(&sameNameAsWorkshop).Error; err != nil {
				t.Fatal(err)
			}
			in.Tasks = append(in.Tasks, WorkTaskInput{BlockID: sameNameAsWorkshop.ID, Name: "Монтаж в одноимённом блоке"})
		}
		if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
			t.Fatal(err)
		}
		// новый код chat: повторяем работу каждого цеха во второй половине месяца.
		in.DayID = book.Days[15].ID
		in.Tasks = []WorkTaskInput{{Name: "Без привязки", Quantity: secondQuantity[i]}}
		if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
			t.Fatal(err)
		}
	}
	// Старые записи могут хранить только позицию, из которой определяется блок.
	if err := f.db.Model(&models.WorkOrderTask{}).Where("position_id = ?", f.position.ID).Update("block_id", 0).Error; err != nil {
		t.Fatal(err)
	}
	// новый код chat: проверяем сохранённый XLSX из обоих режимов выгрузки.
	for _, tc := range []struct {
		name       string
		periods    []PositionExcelPeriod
		quantities map[string][]string
	}{
		{"month", nil, map[string][]string{f.shop.Name: {"5.00"}, f.other.Name: {"13.00"}}},
		{"two periods", []PositionExcelPeriod{{"2028-02-01", "2028-02-15"}, {"2028-02-16", "2028-02-29"}},
			map[string][]string{f.shop.Name: {"2.00", "3.00"}, f.other.Name: {"5.00", "8.00"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := BuildWorkOrderPositionExcel(f.db, f.a.ID, f.book.ID, tc.periods...)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			data, err := file.WriteToBuffer()
			if err != nil {
				t.Fatal(err)
			}
			opened, err := excelize.OpenReader(data)
			if err != nil {
				t.Fatal(err)
			}
			defer opened.Close()
			if sheets := opened.GetSheetList(); len(sheets) != 6 {
				t.Fatal("expected four block sheets and two workshop sheets", sheets)
			}
			byWork := make(map[string]string)
			for _, sheet := range opened.GetSheetList() {
				if sheet == "" || utf8.RuneCountInString(sheet) > 31 || strings.ContainsAny(sheet, "[]:*?/\\") {
					t.Fatal("invalid Excel sheet title", sheet)
				}
				rows, err := opened.GetRows(sheet)
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) < 3 || strings.Join(rows[0], "|") != "№|Наименование работы|Ед.|Объём|Чел.-ч|Материалы|Даты" || len(rows[1]) != 1 || len(rows[2]) != 7 {
					t.Fatal("wrong headers or first work", sheet, rows)
				}
				if rows[2][1] != "Монтаж позиции" && rows[1][0] != "Без позиции" {
					t.Fatal("wrong heading for work without a position", sheet, rows[1])
				}
				if quantities, isWorkshop := tc.quantities[sheet]; isWorkshop {
					if len(rows) != len(quantities)+2 {
						t.Fatal("wrong number of unassigned works", sheet, rows)
					}
					shopIndex := 0
					if sheet == f.other.Name {
						shopIndex = 1
					}
					dates := []string{"01.02 с1-" + workshopQuantity[shopIndex], "16.02 с1-" + secondQuantity[shopIndex]}
					if len(tc.periods) == 0 {
						dates = []string{strings.Join(dates, "; ")}
					}
					for i, quantity := range quantities {
						row := rows[2+i]
						if len(row) != 7 || row[1] != "Без привязки" || row[3] != quantity || row[6] != dates[i] {
							t.Fatalf("%s: wrong work, volume or period in row %d: %v", sheet, 3+i, row)
						}
					}
					continue
				}
				if len(rows) != 3 {
					t.Fatal("extra work on a block sheet", sheet, rows)
				}
				byWork[rows[2][1]] = sheet
			}
			for workshop := range tc.quantities {
				if index, err := opened.GetSheetIndex(workshop); err != nil || index < 0 {
					t.Fatal("missing sheet named after the shift workshop", workshop, err)
				}
			}
			if byWork["Монтаж позиции"] != "Блок" ||
				byWork[f.shop.Name] == "" || byWork[f.other.Name] == "" || strings.EqualFold(byWork[f.shop.Name], byWork[f.other.Name]) {
				t.Fatal("works assigned to wrong block sheets", byWork)
			}
			if sheet := byWork["Монтаж в одноимённом блоке"]; !strings.HasPrefix(sheet, f.shop.Name) || strings.EqualFold(sheet, f.shop.Name) {
				t.Fatal("block colliding with workshop title must have a suffix", sheet)
			}
		})
	}
}

// новый код chat: проверяем заливку конкретной ячейки полученной книги.
func checkPositionExcelFill(t *testing.T, file *excelize.File, sheet string, column, row int, want string) {
	t.Helper()
	cell, err := excelize.CoordinatesToCellName(column, row)
	if err != nil {
		t.Fatal(err)
	}
	styleID, err := file.GetCellStyle(sheet, cell)
	if err != nil {
		t.Fatal(err)
	}
	style, err := file.GetStyle(styleID)
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	if len(style.Fill.Color) > 0 {
		got = style.Fill.Color[0]
	}
	if got != want {
		t.Errorf("%s: expected fill %q, got %q", cell, want, got)
	}
}

// --------- конец нового кода chat
