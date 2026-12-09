// новый код chat: месячный табель из сохранённых смен книги наряд-заданий
package service

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"gorm.io/gorm"
	"project/internal/models"
)

type timesheetShiftKey struct {
	workshop uint
	number   int
}

// Та же палитра HSL, что у смен на странице табеля (насыщенность 65%, светлота 82%).
func timesheetShiftColor(key timesheetShiftKey) string {
	hue := math.Mod((float64(key.workshop)-1)*137.5+float64(key.number-1)*90+130, 360)
	channel := func(n float64) int {
		k := math.Mod(n+hue/30, 12)
		return int(math.Round(255 * (0.82 - 0.117*max(-1.0, min(k-3, 9-k, 1.0)))))
	}
	return fmt.Sprintf("%02X%02X%02X", channel(0), channel(8), channel(4))
}

func BuildWorkOrderTimesheetExcel(db *gorm.DB, agreementID, bookID uint) (*excelize.File, error) {
	var book WorkBookDetail
	var workshops []models.AgreementWorkshop
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		book, err = LoadWorkBook(tx, agreementID, bookID)
		if err != nil {
			return err
		}
		return tx.Select("id", "name").Where("agreement_id=?", agreementID).Find(&workshops).Error
	})
	if err != nil {
		return nil, err
	}
	names := map[uint]string{}
	for _, shop := range workshops {
		names[shop.ID] = shop.Name
	}
	return makeTimesheetWorkbook(book, names)
}

func makeTimesheetWorkbook(book WorkBookDetail, workshops map[uint]string) (*excelize.File, error) {
	type employeeRow struct {
		id      string
		name    string
		byShift map[timesheetShiftKey]map[uint]int64
		total   int64
	}
	employees := map[string]*employeeRow{}
	var rows []*employeeRow
	daily := map[uint]int64{}
	var total int64
	for _, shift := range book.Shifts {
		key := timesheetShiftKey{shift.WorkshopID, shift.Number}
		for _, entry := range shift.Employees {
			id := workPersonKey(entry.EmployeeCardID, entry.EmployeeName)
			r := employees[id]
			if r == nil {
				r = &employeeRow{id: id, name: entry.EmployeeName, byShift: map[timesheetShiftKey]map[uint]int64{}}
				employees[r.id] = r
				rows = append(rows, r)
			}
			if r.byShift[key] == nil {
				r.byShift[key] = map[uint]int64{}
			}
			r.byShift[key][shift.DayID] += entry.HoursHundredths
			r.total += entry.HoursHundredths
			daily[shift.DayID] += entry.HoursHundredths
			total += entry.HoursHundredths
		}
	}
	collator := collate.New(language.Russian)
	sort.Slice(rows, func(i, j int) bool {
		cmp := collator.CompareString(rows[i].name, rows[j].name)
		if cmp == 0 {
			return rows[i].id < rows[j].id
		}
		return cmp < 0
	})

	f := excelize.NewFile()
	const sheet = "Табель"
	var writeErr error
	check := func(err error) {
		if writeErr == nil {
			writeErr = err
		}
	}
	check(f.SetSheetName("Sheet1", sheet))
	cell := func(col, row int) string {
		address, err := excelize.CoordinatesToCellName(col, row)
		check(err)
		return address
	}
	borders := []excelize.Border{}
	for _, side := range []string{"left", "right", "top", "bottom"} {
		borders = append(borders, excelize.Border{Type: side, Color: "DCE1E6", Style: 1})
	}
	style := func(color string, bold bool) int {
		id, err := f.NewStyle(&excelize.Style{Border: borders, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{color}}, Font: &excelize.Font{Bold: bold, Size: 10}, Alignment: &excelize.Alignment{Vertical: "center"}})
		check(err)
		return id
	}
	base, header := style("FFFFFF", false), style("EEF2F5", true)
	lastCol := len(book.Days) + 3
	writeRow := func(row int, values []interface{}, format int) {
		start := cell(1, row)
		check(f.SetSheetRow(sheet, start, &values))
		check(f.SetCellStyle(sheet, start, cell(lastCol, row), format))
	}
	writeRow(1, []interface{}{fmt.Sprintf("Табель по книге наряд-заданий · %02d.%d", book.Month, book.Year)}, header)
	check(f.MergeCell(sheet, "A1", cell(lastCol, 1)))
	check(f.SetRowHeight(sheet, 1, 24))
	headings := []interface{}{"Сотрудник", "Цех / смена"}
	for _, day := range book.Days {
		d, err := time.Parse("2006-01-02", day.Date)
		check(err)
		headings = append(headings, d.Day())
	}
	headings = append(headings, "Итого, ч")
	writeRow(2, headings, header)
	rowNum := 3
	colors := map[timesheetShiftKey]int{}
	for _, r := range rows {
		first := rowNum
		parts := strings.Fields(r.name)
		for i := 1; i < len(parts); i++ {
			initial, _ := utf8.DecodeRuneInString(parts[i])
			parts[i] = string(initial) + "."
		}
		keys := make([]timesheetShiftKey, 0, len(r.byShift))
		for k := range r.byShift {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].workshop == keys[j].workshop {
				return keys[i].number < keys[j].number
			}
			return keys[i].workshop < keys[j].workshop
		})
		for _, key := range keys {
			shop := workshops[key.workshop]
			if shop == "" {
				shop = fmt.Sprintf("Цех № %d", key.workshop)
			}
			values := make([]interface{}, lastCol)
			if rowNum == first {
				values[0] = strings.Join(parts, " ")
				values[lastCol-1] = float64(r.total) / 100
			}
			values[1] = fmt.Sprintf("%s · Смена %d", shop, key.number)
			for i, day := range book.Days {
				if h, ok := r.byShift[key][day.ID]; ok {
					values[i+2] = float64(h) / 100
				}
			}
			writeRow(rowNum, values, base)
			if _, ok := colors[key]; !ok {
				colors[key] = style(timesheetShiftColor(key), false)
			}
			for i := 1; i < lastCol-1; i++ {
				if values[i] != nil {
					address := cell(i+1, rowNum)
					check(f.SetCellStyle(sheet, address, address, colors[key]))
				}
			}
			rowNum++
		}
		if rowNum-first > 1 {
			for _, col := range []int{1, lastCol} {
				check(f.MergeCell(sheet, cell(col, first), cell(col, rowNum-1)))
			}
		}
	}
	totals := make([]interface{}, lastCol)
	totals[0] = "Итого, ч"
	for i, day := range book.Days {
		if h, ok := daily[day.ID]; ok {
			totals[i+2] = float64(h) / 100
		}
	}
	totals[lastCol-1] = float64(total) / 100
	writeRow(rowNum, totals, header)
	check(f.SetColWidth(sheet, "A", "A", 27))
	check(f.SetColWidth(sheet, "B", "B", 30))
	last, _ := excelize.ColumnNumberToName(lastCol)
	check(f.SetColWidth(sheet, last, last, 13))
	check(f.SetPanes(sheet, &excelize.Panes{Freeze: true, XSplit: 2, YSplit: 2, TopLeftCell: "C3", ActivePane: "bottomRight"}))
	if writeErr != nil {
		_ = f.Close()
		return nil, writeErr
	}
	return f, nil
}
