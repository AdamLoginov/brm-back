// новый код chat: выгрузка нескольких смен за один день и итоги без двойного учёта
package service

import (
	"github.com/xuri/excelize/v2"
	"project/internal/models"
	"testing"
)

func TestWorkOrderTimesheetExcel(t *testing.T) {
	book := WorkBookDetail{
		WorkOrderBook: models.WorkOrderBook{Month: 11, Year: 2026},
		Days:          []models.WorkOrderDay{{ID: 1, Date: "2026-11-01"}, {ID: 2, Date: "2026-11-02"}},
	}
	for i, h := range []int64{450, 325} {
		book.Shifts = append(book.Shifts, WorkShiftDetail{
			WorkOrderShift: models.WorkOrderShift{DayID: 1, WorkshopID: 1, Number: i + 1},
			Employees:      []models.WorkOrderEmployee{{EmployeeCardID: 7, EmployeeName: "Иванов Алексей Петрович", HoursHundredths: h}},
		})
	}
	file, err := makeTimesheetWorkbook(book, map[uint]string{1: "Цех 1"})
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := excelize.OpenReader(data)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()
	for address, want := range map[string]string{"A3": "Иванов А. П.", "B3": "Цех 1 · Смена 1", "C3": "4.5", "C4": "3.25", "D3": "", "E3": "7.75", "C5": "7.75", "E5": "7.75"} {
		got, err := saved.GetCellValue("Табель", address)
		if err != nil || got != want {
			t.Fatalf("%s: got %q, want %q (%v)", address, got, want, err)
		}
	}
	first, _ := saved.GetCellStyle("Табель", "C3")
	second, _ := saved.GetCellStyle("Табель", "C4")
	if first == second {
		t.Fatal("смены должны иметь разную заливку")
	}
}
