// --------- новый код chat: сводка всех позиций, точные суммы и пропуски
package service

import (
	"bytes"
	"github.com/xuri/excelize/v2"
	"strings"
	"testing"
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
		rows, err := file.GetRows("Работы по позициям")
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
	rows, err := opened.GetRows("Работы по позициям")
	if err != nil {
		t.Fatal(err)
	}
	found, unassigned, foundEmpty, foundZero := false, false, false, false
	// новый код chat: период завершает каждую строку отчёта.
	if len(rows) == 0 || strings.Join(rows[0], "|") != "№|Наименование работы|Ед.|Объём|Чел.-ч|Материалы|Период" {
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
		if len(row) != 7 || row[6] != "01.02.2028 — 29.02.2028" {
			t.Fatal("wrong month on exported work", row)
		}
		checkPositionExcelFill(t, opened, 7, index+1, "")
		if row[1] == "Без привязки" {
			foundEmpty = true
			for column := 3; column <= 5; column++ {
				if row[column-1] != "" {
					t.Fatalf("expected empty value in column %d: %v", column, row)
				}
				checkPositionExcelFill(t, opened, column, index+1, "E1F2FF")
			}
		}
		if row[1] == "Нулевые часы" {
			foundZero = true
			if row[4] != "0.00" {
				t.Fatal("explicit zero hours must remain numeric", row)
			}
			checkPositionExcelFill(t, opened, 5, index+1, "")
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
			styleID, err := opened.GetCellStyle("Работы по позициям", cell)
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
		in.Tasks[0].Materials[0].Quantity = "1.125"
		if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
			t.Fatal(err)
		}
	}
	first := PositionExcelPeriod{"2028-02-01", "2028-02-02"}
	second := PositionExcelPeriod{"2028-02-29", "2028-02-29"}
	file, err := BuildWorkOrderPositionExcel(f.db, f.a.ID, f.book.ID, first, second)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := file.GetRows("Работы по позициям")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || len(rows[1]) != 1 || !strings.HasPrefix(rows[1][0], "Позиция № 1013") {
		t.Fatal("unexpected position or period sections", rows)
	}
	for i, want := range []struct{ work, materialQuantity, dates, fill string }{
		{"Монтаж|м|5.00|24.00", "2,250 м", "01.02.2028 — 02.02.2028", ""},
		{"Монтаж|м|2.50|12.00", "1,125 м", "29.02.2028 — 29.02.2028", "FFFF00"},
	} {
		row := rows[2+i]
		if len(row) != 7 || strings.Join(row[1:5], "|") != want.work || row[6] != want.dates ||
			!strings.HasPrefix(row[5], "Кабель") || !strings.HasSuffix(row[5], " — "+want.materialQuantity) {
			t.Errorf("unexpected work or material totals in period %d: %v", i+1, row)
		}
		for column := 1; column <= 6; column++ {
			checkPositionExcelFill(t, file, column, 3+i, "")
		}
		checkPositionExcelFill(t, file, 7, 3+i, want.fill)
	}
	for _, invalid := range []PositionExcelPeriod{
		{"2028-02-02", "2028-02-03"}, {"2028-02-04", "2028-02-03"},
		{"2028-02-29", "2028-03-01"}, {"", "2028-02-10"}, {"2028-02-30", "2028-02-30"},
	} {
		if _, err := positionPeriodLabels([]PositionExcelPeriod{first, invalid}, book); err == nil {
			t.Errorf("invalid range accepted: %+v", invalid)
		}
	}
}

// новый код chat: проверяем заливку конкретной ячейки полученной книги.
func checkPositionExcelFill(t *testing.T, file *excelize.File, column, row int, want string) {
	t.Helper()
	cell, err := excelize.CoordinatesToCellName(column, row)
	if err != nil {
		t.Fatal(err)
	}
	styleID, err := file.GetCellStyle("Работы по позициям", cell)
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
