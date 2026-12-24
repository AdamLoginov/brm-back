// --------- новый код chat: ведомость выбранной позиции в исходном шаблоне
package service

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"project/internal/models"
)

//go:embed templates/work_order_position_statement.xlsx
var workPositionStatementTemplate []byte

func BuildWorkOrderPositionStatement(db *gorm.DB, agreementID, bookID, positionID uint) (*excelize.File, error) {
	return buildWorkOrderStatement(db, agreementID, bookID, positionID, 0, 0)
}

// новый код chat: ведомость работ блока без позиции.
func BuildWorkOrderBlockStatement(db *gorm.DB, agreementID, bookID, blockID uint) (*excelize.File, error) {
	return buildWorkOrderStatement(db, agreementID, bookID, 0, blockID, 0)
}

func buildWorkOrderStatement(db *gorm.DB, agreementID, bookID, positionID, blockID, shopID uint) (*excelize.File, error) {
	var book WorkBookDetail
	var position models.AgreementWorkPosition
	var block models.AgreementWorkBlock
	var shop models.AgreementWorkshop
	var units []models.MeasurementUnit
	var materials []models.WarehouseMaterial // новый код chat: справочник материалов для строк ведомости
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		book, err = loadReportBook(tx, agreementID, bookID)
		if err != nil {
			return err
		}
		if positionID == 0 && blockID == 0 && shopID == 0 {
			return gorm.ErrRecordNotFound
		}
		if positionID != 0 {
			if err = tx.Where("id = ? AND agreement_id = ?", positionID, agreementID).First(&position).Error; err != nil {
				return err
			}
		} else {
			position.BlockID = blockID
		} // новый код chat
		if position.BlockID != 0 {
			if err = tx.Where("id = ? AND agreement_id = ?", position.BlockID, agreementID).First(&block).Error; err != nil {
				return err
			}
			shopID = block.WorkshopID
		}
		if err = tx.Where("id = ? AND agreement_id = ?", shopID, agreementID).First(&shop).Error; err != nil {
			return err
		}
		if err := tx.Where("agreement_id = ?", agreementID).Order("name, id").Find(&materials).Error; err != nil {
			return err
		}
		return tx.Find(&units).Error
	})
	if err != nil {
		return nil, err
	}
	f, err := excelize.OpenReader(bytes.NewReader(workPositionStatementTemplate))
	if err != nil {
		return nil, err
	}
	if err = fillWorkPositionStatement(f, f.GetSheetName(0), book, position, block, shop, units, materials); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// --------- новый код chat: заполняем места подписей в исходных координатах шаблона.
func fillWorkshopStatementSigners(f *excelize.File, sheet string, settings *models.WorkshopStatementSigners) (int, error) {
	const firstRow, templateRows = 26, 4
	if settings == nil {
		settings = &models.WorkshopStatementSigners{}
	}
	if err := f.SetCellStr(sheet, "A4", settings.Approver.Position); err != nil {
		return 0, err
	}
	if err := f.SetCellStr(sheet, "A5", settings.Approver.Name); err != nil {
		return 0, err
	}

	signers := settings.Signers
	if len(signers) == 0 {
		signers = make([]models.StatementSigner, templateRows)
	}
	lastTemplateRow := firstRow + templateRows - 1
	lastSignerRow := firstRow + len(signers) - 1
	for row := lastTemplateRow; row > lastSignerRow; row-- {
		if err := f.RemoveRow(sheet, row); err != nil {
			return 0, err
		}
	}
	for row := lastTemplateRow; row < lastSignerRow; row++ {
		if err := f.DuplicateRow(sheet, row); err != nil {
			return 0, err
		}
	}
	for i, signer := range signers {
		row := firstRow + i
		// новый код chat: одна общая ячейка B–D для должности каждого подписанта.
		if err := f.MergeCell(sheet, fmt.Sprintf("B%d", row), fmt.Sprintf("D%d", row)); err != nil {
			return 0, err
		}
		if err := f.SetCellStr(sheet, fmt.Sprintf("B%d", row), signer.Position); err != nil {
			return 0, err
		}
		if err := f.SetCellStr(sheet, fmt.Sprintf("F%d", row), signer.Name); err != nil {
			return 0, err
		}
		// новый код chat: шрифт должности и ФИО в нижнем блоке подписей.
		for _, column := range []string{"B", "F"} {
			cell := fmt.Sprintf("%s%d", column, row)
			if _, err := setStatementSignerFont(f, sheet, cell); err != nil {
				return 0, err
			}
		}
	}
	return len(signers) - templateRows, nil
}

// --------- конец нового кода chat

// новый код chat: единое заполнение листа для отдельной и общей выгрузки.
const statementHoursHeader = "Примечание /\nТрудозатраты\nчел. час"

func setStatementHoursHeader(f *excelize.File, sheet string) error {
	if err := f.SetCellStr(sheet, "F12", statementHoursHeader); err != nil {
		return err
	}
	id, err := f.GetCellStyle(sheet, "F12")
	if err != nil {
		return err
	}
	style, err := f.GetStyle(id)
	if err != nil {
		return err
	}
	style.Alignment = &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}
	id, err = f.NewStyle(style)
	if err != nil {
		return err
	}
	if err := f.SetCellStyle(sheet, "F12", "F12", id); err != nil {
		return err
	}
	height, err := f.GetRowHeight(sheet, 12)
	if err != nil || height >= 48 {
		return err
	}
	return f.SetRowHeight(sheet, 12, 48)
}

func fillWorkPositionStatement(f *excelize.File, sheet string, book WorkBookDetail, position models.AgreementWorkPosition, block models.AgreementWorkBlock, shop models.AgreementWorkshop, units []models.MeasurementUnit, materials []models.WarehouseMaterial) error {
	signatureRowDelta, err := fillWorkshopStatementSigners(f, sheet, shop.StatementSigners) // новый код chat
	if err != nil {
		return err
	}
	lines := statementLines(book, position, block, shop, units, materials)
	var writeErr error
	check := func(err error) {
		if writeErr == nil {
			writeErr = err
		}
	}
	// --------- новый код chat: оставляем по одной строке с границами на каждую работу.
	const firstWorkRow, lastTemplateWorkRow = 14, 22
	lastWorkRow := firstWorkRow + len(lines) - 1
	rowDelta := lastWorkRow - lastTemplateWorkRow
	for row := lastTemplateWorkRow; row > lastWorkRow; row-- {
		if err := f.RemoveRow(sheet, row); err != nil {
			return err
		}
	}
	for row := lastTemplateWorkRow; row < lastWorkRow; row++ {
		if err := f.DuplicateRow(sheet, row); err != nil {
			return err
		}
	}
	// --------- конец нового кода chat
	lastDay := time.Date(book.Year, time.Month(book.Month)+1, 0, 0, 0, 0, 0, time.UTC)
	check(f.SetCellStr(sheet, "A9", "ВЕДОМОСТЬ ОБЪЕМОВ РАБОТ от "+lastDay.Format("02.01.2006")+"г."))
	heading := statementHeading(position, block, shop)
	check(f.SetCellStr(sheet, "A10", heading))
	height := float64((len([]rune(heading))/85 + 1) * 18)
	if height < 45.6 {
		height = 45.6
	}
	if height > 409 {
		height = 409
	}
	check(f.SetRowHeight(sheet, 10, height))
	check(setStatementHoursHeader(f, sheet))
	// новый код chat: работы получают целые номера, материалы — текстовые номера вида 11.1.
	row := firstWorkRow
	for _, line := range lines {
		number, name, unit, quantity, hours, note := line.number, line.name, line.unit, line.quantity, line.hours, line.note
		var last any = note
		if _, work := number.(int); work {
			last = float64(hours) / 100
		}
		values := []interface{}{number, name, unit, float64(quantity) / 1000, "", last}
		check(f.SetSheetRow(sheet, fmt.Sprintf("A%d", row), &values))
		if _, work := number.(int); work {
			_, err := setStatementHoursFont(f, sheet, row)
			check(err)
		}
		if note != "" {
			cell := fmt.Sprintf("F%d", row)
			styleID, err := f.GetCellStyle(sheet, cell)
			check(err)
			style, err := f.GetStyle(styleID)
			check(err)
			if err == nil {
				if style.Font == nil {
					style.Font = &excelize.Font{}
				}
				style.Font.Size, style.Font.Bold = 8, false
				id, err := f.NewStyle(style)
				check(err)
				check(f.SetCellStyle(sheet, cell, cell, id))
			}
		}
		// Сохраняем стили исходного шаблона, увеличивая высоту для длинных названий.
		lines := 0
		for _, line := range strings.Split(name, "\n") {
			lines += len([]rune(line))/28 + 1
		}
		h := float64(lines*16 + 8)
		if h < 24 {
			h = 24
		}
		if h > 409 {
			h = 409
		}
		check(f.SetRowHeight(sheet, row, h))
		row++
	}
	// новый код chat: область печати заканчивается после сдвинутого блока подписей.
	for _, name := range f.GetDefinedName() {
		if name.Name == "_xlnm.Print_Area" && name.Scope == sheet {
			check(f.DeleteDefinedName(&name))
		}
	}
	check(f.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Area", Scope: sheet, RefersTo: fmt.Sprintf("'%s'!$A$1:$F$%d", strings.ReplaceAll(sheet, "'", "''"), 34+rowDelta+signatureRowDelta)})) // новый код chat
	return writeErr
}

// новый код chat: все ведомости месяца отдельными файлами в ZIP-архиве.
func BuildAllWorkOrderPositionStatements(db *gorm.DB, agreementID, bookID uint) ([]byte, error) {
	var book WorkBookDetail
	var positions []models.AgreementWorkPosition
	var blocks []models.AgreementWorkBlock
	var shops []models.AgreementWorkshop
	var materials []models.WarehouseMaterial // новый код chat: единый справочник для всех файлов архива
	var units []models.MeasurementUnit
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		book, err = loadReportBook(tx, agreementID, bookID)
		if err != nil {
			return err
		}
		for _, q := range []*gorm.DB{tx.Where("agreement_id = ?", agreementID).Order("block_id, number, id").Find(&positions), tx.Where("agreement_id = ?", agreementID).Find(&blocks), tx.Where("agreement_id = ?", agreementID).Find(&shops), tx.Find(&units)} {
			if q.Error != nil {
				return q.Error
			}
		}
		return tx.Where("agreement_id = ?", agreementID).Order("name, id").Find(&materials).Error
	})
	if err != nil {
		return nil, err
	}
	used := map[uint]bool{}
	for _, shift := range book.Shifts {
		for _, task := range shift.Tasks {
			if !task.Accounted && task.PositionID != 0 {
				used[task.PositionID] = true
			}
		}
	}
	selected := []models.AgreementWorkPosition{}
	for _, position := range positions {
		if used[position.ID] {
			selected = append(selected, position)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("В книге нет работ по позициям для выгрузки") // новый код chat
	}
	blockMap := map[uint]models.AgreementWorkBlock{}
	for _, block := range blocks {
		blockMap[block.ID] = block
	}
	shopMap := map[uint]models.AgreementWorkshop{}
	for _, shop := range shops {
		shopMap[shop.ID] = shop
	}
	// новый код chat: каждый файл создаётся из чистого шаблона и помещается в ZIP.
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	seen := map[string]bool{}
	for _, position := range selected {
		block, ok := blockMap[position.BlockID]
		if !ok {
			return nil, gorm.ErrRecordNotFound
		}
		shop, ok := shopMap[block.WorkshopID]
		if !ok {
			return nil, gorm.ErrRecordNotFound
		}
		file, err := excelize.OpenReader(bytes.NewReader(workPositionStatementTemplate))
		if err != nil {
			return nil, err
		}
		err = fillWorkPositionStatement(file, file.GetSheetName(0), book, position, block, shop, units, materials)
		if err != nil {
			file.Close()
			return nil, err
		}
		buffer, err := file.WriteToBuffer()
		file.Close()
		if err != nil {
			return nil, err
		}
		base := workStatementFilename(block.Name, position.Number, position.Name)
		name := base
		for suffix := 2; seen[strings.ToLower(name)]; suffix++ {
			name = fmt.Sprintf("%s (%d).xlsx", strings.TrimSuffix(base, ".xlsx"), suffix)
		}
		seen[strings.ToLower(name)] = true
		entry, err := archive.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err = entry.Write(buffer.Bytes()); err != nil {
			return nil, err
		}
	}
	if err = archive.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

// новый код chat: читаемые безопасные имена файлов, без путей и недопустимых символов.
func workStatementFilename(block, number, name string) string {
	block = regexp.MustCompile(`(?i)^блок\s*(?:№\s*)?`).ReplaceAllString(strings.TrimSpace(block), "")
	value := fmt.Sprintf("Ведомость объемов работ Б%s поз.%s %s", block, number, name)
	value = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`\\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, value)
	value = strings.TrimRight(strings.Join(strings.Fields(value), " "), ". ")
	runes := []rune(value)
	if len(runes) > 180 {
		value = string(runes[:180])
	}
	return value + ".xlsx"
}

// --------- конец нового кода chat

// новый код chat: строки и заголовок используются и для проверки актуальности без Excel.
type statementLine struct {
	number      any
	name, unit  string
	quantity    int64
	hours       int64
	note        string
}

func statementLines(book WorkBookDetail, position models.AgreementWorkPosition, block models.AgreementWorkBlock, shop models.AgreementWorkshop, units []models.MeasurementUnit, materials []models.WarehouseMaterial) []statementLine {
	unitNames := map[uint]string{}
	for _, u := range units {
		unitNames[u.ID] = u.Name
	}
	type work struct {
		name            string
		unit            uint
		quantity, hours int64
		usage           map[uint]int64 // новый код chat: расход по каждой работе
	}
	groups := map[string]*work{}
	for _, shift := range book.Shifts {
		if block.ID == 0 && shift.WorkshopID != shop.ID { // новый код chat: нераспределённые работы только выбранного цеха
			continue
		}
		for _, task := range shift.Tasks {
			if task.PositionID != position.ID || task.Accounted {
				continue
			}
			if position.ID == 0 && task.BlockID != block.ID {
				continue
			} // новый код chat: не смешиваем работы разных блоков
			key := fmt.Sprintf("%s\x00%d", strings.ToLower(strings.Join(strings.Fields(task.Name), " ")), task.UnitID)
			if groups[key] == nil {
				groups[key] = &work{name: task.Name, unit: task.UnitID, usage: make(map[uint]int64)}
			}
			for _, m := range task.Materials {
				groups[key].usage[m.MaterialID] += m.QuantityThousandths
			}
			groups[key].quantity += workQuantityThousandths(task.WorkOrderTask) // новый код chat
			if !task.HoursNotSpecified {
				groups[key].hours += task.HoursHundredths
			}
		}
	}
	keys := []string{}
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := []statementLine{}
	writeRow := func(number any, name string, unitID uint, quantity, hours int64, note string) {
		unit := unitNames[unitID]
		if unit == "" {
			unit = "—"
		}
		lines = append(lines, statementLine{number, name, unit, quantity, hours, note})
	}
	for index, key := range keys {
		item := groups[key]
		writeRow(index+1, item.name, item.unit, item.quantity, item.hours, "")
		materialIndex := 0
		for _, material := range materials {
			if amount, ok := item.usage[material.ID]; ok {
				materialIndex++
				writeRow(fmt.Sprintf("%d.%d", index+1, materialIndex), material.Name, material.UnitID, amount, 0, material.OwnerNote())
			}
		}
	}
	return lines
}
var statementBuilding = regexp.MustCompile(`(?i)^(?:блок\s*)?№?\s*зд\s*\.?\s*№?\s*([0-9].*)$`)

func statementHeading(position models.AgreementWorkPosition, block models.AgreementWorkBlock, shop models.AgreementWorkshop) string {
	// новый код chat: собираем A10 только из реквизитов выбранной группы.
	clean := func(value string) string {
		return strings.TrimRight(strings.Join(strings.Fields(value), " "), ". ")
	}
	label := func(name, prefix string) string {
		name = clean(name)
		pattern := regexp.MustCompile(`(?i)^(?:` + prefix + `\s*|№\s*)+`)
		value := pattern.ReplaceAllString(name, "")
		if value == "" {
			return prefix
		}
		return prefix + " № " + value
	}
	parts := []string{"Зд. 622", label(shop.Name, "Цех")}
	if block.ID != 0 {
		parts = append([]string{`ГМЗ ПАО "ППГХО"`}, parts...)
		if match := statementBuilding.FindStringSubmatch(clean(block.Name)); match != nil {
			parts[1] = "Зд. " + match[1]
		} else {
			parts = append(parts, label(block.Name, "Блок"))
		}
		if position.ID != 0 {
			if name := clean(position.Name); name != "" {
				parts = append(parts, name)
			}
			if number := strings.TrimLeft(clean(position.Number), "№ "); number != "" {
				parts = append(parts, "Поз. № "+number)
			}
		}
	}
	return strings.Join(parts, ". ") + "."
}
