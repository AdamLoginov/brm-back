// --------- новый код chat: сводка работ по позициям на отдельных листах блоков
package service

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type positionExcelGroup struct {
	entries         []string
	name, unit      string
	quantity, hours int64
	hasHours        bool // новый код chat: явно введённые нулевые часы остаются числом
	materials       map[string]int64
}

// новый код chat: границы периодов включаются в отчёт
type PositionExcelPeriod struct{ From, To string }

// новый код chat: имя вкладки Excel должно быть допустимым и уникальным внутри книги.
func positionExcelSheetName(name string, used map[string]bool) string {
	base := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`:\/?*[]`, r) {
			return '-'
		}
		return r
	}, name)
	base = strings.Trim(base, " '")
	if base == "" {
		base = "Блок"
	}
	for n := 1; ; n++ {
		suffix := ""
		if n > 1 {
			suffix = fmt.Sprintf(" (%d)", n)
		}
		title := base
		remaining := excelize.MaxSheetNameLength - len(suffix)
		for i, r := range base {
			remaining -= utf16.RuneLen(r)
			if remaining < 0 {
				title = base[:i]
				break
			}
		}
		title = strings.TrimRight(title, " '") + suffix
		key := strings.ToLower(title)
		if !used[key] {
			used[key] = true
			return title
		}
	}
}

func validatePositionPeriods(periods []PositionExcelPeriod, book WorkBookDetail) error {
	if len(periods) == 0 {
		return nil
	}
	if len(periods) > 2 {
		return fmt.Errorf("Укажите не более двух периодов")
	}
	for i, p := range periods {
		from, e1 := time.Parse(time.DateOnly, p.From)
		to, e2 := time.Parse(time.DateOnly, p.To)
		if e1 != nil || e2 != nil || from.After(to) || from.Year() != book.Year || int(from.Month()) != book.Month || to.Year() != book.Year || int(to.Month()) != book.Month {
			return fmt.Errorf("Период %d должен находиться в месяце книги. Проверьте даты начала и окончания", i+1)
		}
	}
	if len(periods) == 2 && periods[0].From <= periods[1].To && periods[1].From <= periods[0].To {
		return fmt.Errorf("Периоды не должны пересекаться")
	}
	return nil
}

func BuildWorkOrderPositionExcel(db *gorm.DB, agreementID, bookID uint, periods ...PositionExcelPeriod) (*excelize.File, error) {
	var state workExcelState
	// В расшифровке сохраняем объём книги до подстановки общего объёма ведомости.
	original := make(map[uint]int64)
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		state, err = loadWorkExcelState(tx, agreementID, bookID)
		if err == nil {
			for _, shift := range state.Book.Shifts {
				for _, task := range shift.Tasks {
					original[task.ID] = workQuantityThousandths(task.WorkOrderTask)
				}
			}
			projectReportTasks(tx, &state.Book)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	label := func(kind, id string) string {
		value := state.Refs[kind][id]
		if _, name, ok := strings.Cut(value, " | "); ok {
			return name
		}
		if id == "" || id == "0" {
			return "—"
		}
		return "№ " + id
	}
	if err := validatePositionPeriods(periods, state.Book); err != nil {
		return nil, err
	}
	dates := map[uint]string{}
	dayPeriod := map[uint]int{}
	for _, d := range state.Book.Days {
		date, err := time.Parse(time.DateOnly, d.Date)
		if err != nil {
			return nil, err
		}
		dates[d.ID] = date.Format("02.01")
		for i, p := range periods {
			if d.Date >= p.From && d.Date <= p.To {
				dayPeriod[d.ID] = i
			}
		}
	}
	// новый код chat: у одной работы остаются отдельные значения для каждого периода
	type positionWorks map[string][]*positionExcelGroup
	type blockPositions map[string]positionWorks
	byBlock := map[uint]blockPositions{}    // новый код chat: группируем по ID, даже если названия блоков совпадают
	byWorkshop := map[uint]blockPositions{} // новый код chat: работы без блока отдельно для каждого цеха смены
	shifts := state.Book.Shifts
	sort.SliceStable(shifts, func(i, j int) bool {
		if shifts[i].DayID == shifts[j].DayID {
			return shifts[i].Number < shifts[j].Number
		}
		return dates[shifts[i].DayID] < dates[shifts[j].DayID]
	})
	for _, shift := range shifts {
		period, inRange := dayPeriod[shift.DayID]
		if len(periods) > 0 && !inRange {
			continue
		}
		for _, task := range shift.Tasks {
			if task.Accounted { // новый код chat: исключаем работу и её материалы до группировки по позициям
				continue
			}
			position := workKey(task.PositionID)
			blockID := task.BlockID
			if blockID == 0 {
				blockID = state.PositionBlocks[task.PositionID]
			}
			buckets, id := byBlock, blockID
			if blockID == 0 {
				buckets, id = byWorkshop, shift.WorkshopID
			}
			sections := buckets[id]
			if sections == nil {
				sections = blockPositions{}
				buckets[id] = sections
			}
			if sections[position] == nil {
				sections[position] = positionWorks{}
			}
			key := fmt.Sprintf("%s\x00%d", strings.ToLower(strings.Join(strings.Fields(task.Name), " ")), task.UnitID)
			groups := sections[position][key]
			if groups == nil {
				groups = make([]*positionExcelGroup, max(1, len(periods)))
				sections[position][key] = groups
			}
			group := groups[period]
			if group == nil {
				group = &positionExcelGroup{name: task.Name, unit: workKey(task.UnitID), materials: map[string]int64{}}
				groups[period] = group
			}
			group.quantity += workQuantityThousandths(task.WorkOrderTask) // новый код chat
			amount := "—"
			if q := original[task.ID]; q != 0 {
				amount = strings.Replace(strings.TrimRight(strings.TrimRight(workDecimal(q, 3), "0"), "."), ".", ",", 1)
			}
			group.entries = append(group.entries, fmt.Sprintf("%s с%d-%s", dates[shift.DayID], shift.Number, amount))
			if !task.HoursNotSpecified {
				group.hours += task.HoursHundredths
				group.hasHours = true
			}
			for _, usage := range task.Materials {
				group.materials[workKey(usage.MaterialID)] += usage.QuantityThousandths
			}
		}
	}
	materialUnits := map[string]string{}
	materialOwners := map[string]string{} // новый код chat
	for _, material := range state.Stock {
		materialUnits[workKey(material.ID)] = label("units", workKey(material.UnitID))
		materialOwners[workKey(material.ID)] = material.OwnerNote()
	}
	materialText := func(totals map[string]int64) string {
		keys := []string{}
		for key := range totals {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool { return label("materials", keys[i]) < label("materials", keys[j]) })
		lines := []string{}
		for _, key := range keys {
			lines = append(lines, fmt.Sprintf("%s · %s — %s %s", label("materials", key), materialOwners[key], strings.ReplaceAll(workDecimal(totals[key], 3), ".", ","), materialUnits[key]))
		}
		if len(lines) == 0 {
			return "—"
		}
		return strings.Join(lines, "\n")
	}
	f := excelize.NewFile()
	var writeErr error
	check := func(err error) {
		if writeErr == nil {
			writeErr = err
		}
	}
	style := func(value *excelize.Style) int { id, err := f.NewStyle(value); check(err); return id }
	// новый код chat: чёрный текст, белый фон и тонкие границы всех ячеек.
	borders := []excelize.Border{{Type: "left", Color: "000000", Style: 1}, {Type: "right", Color: "000000", Style: 1}, {Type: "top", Color: "000000", Style: 1}, {Type: "bottom", Color: "000000", Style: 1}}
	cellStyle := excelize.Style{Border: borders, Font: &excelize.Font{Size: 11, Color: "000000"}, Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}}
	base := style(&cellStyle)
	// новый код chat: сохраняем тонкие границы и шрифт при подсветке ячейки
	withFill := func(color string) int {
		s := cellStyle
		s.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{color}}
		return style(&s)
	}
	missing := withFill("E1F2FF")
	dateStyle := cellStyle
	dateStyle.Font = &excelize.Font{Family: "Calibri", Size: 9, Color: "000000"}
	firstPeriod := style(&dateStyle)
	dateStyle.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFFF00"}}
	secondPeriod := style(&dateStyle)
	header := style(&excelize.Style{Border: borders, Font: &excelize.Font{Bold: true, Size: 11, Color: "000000"}, Alignment: &excelize.Alignment{WrapText: true, Vertical: "center"}})
	sectionStyle := header
	format := "#,##0.00#" // новый код chat: прежние два знака и третий при необходимости
	number := style(&excelize.Style{Border: borders, CustomNumFmt: &format, Font: &excelize.Font{Size: 11, Color: "000000"}, Alignment: &excelize.Alignment{Vertical: "top"}})
	// новый код chat: у каждого блока своя шапка, настройки листа и список позиций.
	writeBlock := func(sheet string, sections blockPositions) {
		write := func(row int, values []interface{}) { check(f.SetSheetRow(sheet, fmt.Sprintf("A%d", row), &values)) }
		merge := func(row int, text string, format int) {
			write(row, []interface{}{text})
			check(f.MergeCell(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row)))
			check(f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row), format))
		}
		// новый код chat: таблица начинается сразу с названий колонок.
		write(1, []interface{}{"№", "Наименование работы", "Ед.", "Объём", "Чел.-ч", "Материалы", "Даты"})
		check(f.SetCellStyle(sheet, "A1", "G1", header))
		keys := []string{}
		for key := range sections {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool { return label("positions", keys[i]) < label("positions", keys[j]) })
		row := 2
		// новый код chat: позиция, блок, цех — без внутренних ID справочников.
		refIDs := regexp.MustCompile(`\d+ \| `)
		for _, position := range keys {
			title := "Позиция " + refIDs.ReplaceAllString(label("positions", position), "")
			if position == "0" {
				title = "Без позиции"
			}
			merge(row, title, sectionStyle)
			check(f.SetRowHeight(sheet, row, 36))
			row++
			firstWorkRow := row
			works := sections[position]
			names := make([]string, 0, len(works))
			for key := range works {
				names = append(names, key)
			}
			sort.Strings(names)
			for _, key := range names {
				for period, group := range works[key] {
					if group == nil {
						continue
					}
					text := materialText(group.materials)
					// новый код chat: отсутствующие значения — пустые ячейки Excel
					entries := strings.Join(group.entries, "; ")
					values := []interface{}{row - firstWorkRow + 1, group.name, nil, nil, nil, text, entries}
					if group.unit != "0" {
						values[2] = label("units", group.unit)
					}
					if group.quantity != 0 {
						values[3] = float64(group.quantity) / 1000
					}
					if group.hasHours {
						values[4] = float64(group.hours) / 100
					}
					write(row, values)
					check(f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("G%d", row), base))
					check(f.SetCellStyle(sheet, fmt.Sprintf("D%d", row), fmt.Sprintf("E%d", row), number))
					for i, col := range []string{"C", "D", "E"} {
						if values[2+i] == nil {
							cell := fmt.Sprintf("%s%d", col, row)
							check(f.SetCellStyle(sheet, cell, cell, missing))
						}
					}
					cell := fmt.Sprintf("G%d", row)
					check(f.SetCellStyle(sheet, cell, cell, []int{firstPeriod, secondPeriod}[period]))
					lines := len([]rune(group.name))/48 + 1
					materialLines := 0
					for _, line := range strings.Split(text, "\n") {
						materialLines += len([]rune(line))/55 + 1
					}
					if materialLines > lines {
						lines = materialLines
					}
					dateLines := len([]rune(entries))/42 + 1
					height := float64(max(lines*16, dateLines*14) + 10)
					if height > 409 {
						height = 409
					}
					check(f.SetRowHeight(sheet, row, height))
					row++
				}
			}
		}
		if len(keys) == 0 {
			merge(2, "Нет работ для выгрузки.", base)
		}
		for _, col := range []struct {
			name  string
			width float64
		}{{"A", 6}, {"B", 52}, {"C", 10}, {"D", 14}, {"E", 14}, {"F", 65}, {"G", 48}} {
			check(f.SetColWidth(sheet, col.name, col.name, col.width))
		}
		check(f.SetRowHeight(sheet, 1, 30))
		check(f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}))
	}

	// новый код chat: при совпадении названий различаем блоки по цеху.
	blockNames := map[uint]string{}
	shops := map[uint]string{}
	nameCount := map[string]int{}
	for _, block := range state.Blocks {
		if _, present := byBlock[block.ID]; present {
			blockNames[block.ID] = block.Name
			shops[block.ID] = label("shops", workKey(block.WorkshopID))
			nameCount[strings.ToLower(block.Name)]++
		}
	}
	// --------- новый код chat: листы цехов следуют за блоками и получают названия из справочника
	type reportSheet struct {
		id        uint
		name      string
		positions blockPositions
	}
	workshopSheets := make([]reportSheet, 0, len(byWorkshop))
	for id, positions := range byWorkshop {
		name := label("shops", workKey(id))
		if id == 0 {
			name = "Цех не указан"
		} else if state.Refs["shops"][workKey(id)] == "" {
			name = fmt.Sprintf("Цех № %d", id)
		}
		workshopSheets = append(workshopSheets, reportSheet{id, name, positions})
	}
	blockSheets := make([]reportSheet, 0, len(byBlock))
	for id, positions := range byBlock {
		name := blockNames[id]
		if name == "" {
			name = fmt.Sprintf("Блок № %d", id)
		} else if nameCount[strings.ToLower(name)] > 1 {
			name += " · " + shops[id]
		}
		blockSheets = append(blockSheets, reportSheet{id, name, positions})
	}
	usedNames := map[string]bool{"history": true}
	// Зарезервируем имена цехов первыми на случай одноимённого блока.
	for _, group := range [][]reportSheet{workshopSheets, blockSheets} {
		sort.Slice(group, func(i, j int) bool {
			if group[i].name == group[j].name {
				return group[i].id < group[j].id
			}
			return group[i].name < group[j].name
		})
		for i := range group {
			group[i].name = positionExcelSheetName(group[i].name, usedNames)
		}
	}
	sheets := append(blockSheets, workshopSheets...)
	if len(sheets) == 0 {
		sheets = []reportSheet{{name: "Работы по позициям"}}
	}
	for i, sheet := range sheets {
		if i == 0 {
			check(f.SetSheetName("Sheet1", sheet.name))
		} else {
			_, err := f.NewSheet(sheet.name)
			check(err)
		}
		if writeErr != nil {
			break
		}
		writeBlock(sheet.name, sheet.positions)
	}
	// --------- конец нового кода chat
	if writeErr != nil {
		f.Close()
		return nil, writeErr
	}
	return f, nil
}

// --------- конец нового кода chat
