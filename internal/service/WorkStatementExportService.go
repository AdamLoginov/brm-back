// новый код chat: выгрузка сохранённых ведомостей договора по цехам
package service

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"project/internal/models"
)

// новый код chat: нижняя граница сохранённой формы включает пустые строки подписантов.
func StatementPrintLastRow(workbook []byte) int {
	file, err := excelize.OpenReader(bytes.NewReader(workbook))
	if err != nil {
		return 0
	}
	defer file.Close()
	for _, name := range file.GetDefinedName() {
		if name.Name == "_xlnm.Print_Area" {
			_, end, ok := strings.Cut(name.RefersTo, ":")
			if ok {
				_, row, err := excelize.CellNameToCoordinates(strings.ReplaceAll(end, "$", ""))
				if err == nil {
					return row
				}
			}
		}
	}
	return 0
}

func statementFilePart(value string, limit int) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`\/:*?"<>|[]`, r) {
			return '_'
		}
		return r
	}, value)
	if runes := []rune(name); len(runes) > limit {
		name = string(runes[:limit])
	}
	return strings.Trim(name, " .'")
}

// новый код chat: имя снимка по печатному номеру и месту выполнения работ.
func statementDownloadName(doc models.WorkStatementDocument) string {
	name := "Ведомость объемов работ"
	if doc.Number > 0 {
		name += fmt.Sprintf(" № %d", doc.Number)
	}
	position, _, _ := strings.Cut(doc.PositionLabel, " · ")
	switch {
	case doc.Kind == "position" && strings.TrimSpace(position) != "":
		name += " поз. " + strings.TrimSpace(position)
	default:
		label, prefix := strings.TrimSpace(doc.WorkshopName), "Цех"
		if doc.Kind != "shop" && strings.TrimSpace(doc.BlockName) != "" {
			label, prefix = strings.TrimSpace(doc.BlockName), "Блок"
		}
		if label != "" {
			if !strings.HasPrefix(strings.ToLower(label), strings.ToLower(prefix)) {
				label = prefix + " " + label
			}
			name += " " + label
		}
	}
	return statementFilePart(strings.ReplaceAll(name, "/", "-"), 160) + ".xlsx"
}

func StatementDownloadName(db *gorm.DB, doc models.WorkStatementDocument) (string, error) {
	if doc.WorkshopName == "" {
		if err := statementLabels(db, &doc); err != nil {
			return "", err
		}
	}
	return statementDownloadName(doc), nil
}

func ExportSavedStatements(db *gorm.DB, agreement uint, shop string, archive bool) ([]byte, error) {
	var docs []models.WorkStatementDocument
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("sheet", "workbook").Where("agreement_id = ?", agreement).Order("period, id").Find(&docs).Error; err != nil {
			return err
		}
		selected := docs[:0]
		for _, doc := range docs {
			if doc.WorkshopName == "" {
				if err := statementLabels(tx, &doc); err != nil {
					return err
				}
			}
			if doc.WorkshopName == "" {
				doc.WorkshopName = "Цех не определён"
			}
			if !archive && doc.WorkshopName != shop {
				continue
			}
			if err := tx.Model(&models.WorkStatementDocument{}).Where("agreement_id = ? AND id = ?", agreement, doc.ID).Select("workbook").Take(&doc).Error; err != nil {
				return err
			}
			selected = append(selected, doc)
		}
		docs = selected
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	for i := range docs {
		docs[i].Workbook, err = StatementDownloadBytes(docs[i].Workbook)
		if err != nil {
			return nil, err
		}
	}
	if !archive {
		return statementWorkshopWorkbook(docs)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	folders := map[string]string{}
	used := map[string]bool{}
	for _, doc := range docs {
		folder := folders[doc.WorkshopName]
		if folder == "" {
			folder = statementFilePart(doc.WorkshopName, 80)
			if folder == "" {
				folder = "Цех"
			}
			base := folder
			for n := 2; used[strings.ToLower(folder)]; n++ {
				folder = fmt.Sprintf("%s (%d)", base, n)
			}
			used[strings.ToLower(folder)] = true
			folders[doc.WorkshopName] = folder
		}
		// новый код chat: одинаковые имена старых ведомостей различаем внутри папки.
		base := folder + "/" + statementDownloadName(doc)
		name := base
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s (%d).xlsx", strings.TrimSuffix(base, ".xlsx"), n)
		}
		used[strings.ToLower(name)] = true
		w, err := z.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err = w.Write(doc.Workbook); err != nil {
			return nil, err
		}
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// новый код chat: применяем размер шрифта и к ранее сохранённым Excel-снимкам.
func setStatementSignerFont(f *excelize.File, sheet, cell string) (bool, error) {
	id, err := f.GetCellStyle(sheet, cell)
	if err != nil {
		return false, err
	}
	style, err := f.GetStyle(id)
	if err != nil {
		return false, err
	}
	if style.Font == nil {
		style.Font = &excelize.Font{}
	}
	if style.Font.Size == 9 {
		return false, nil
	}
	style.Font.Size = 9
	id, err = f.NewStyle(style)
	if err != nil {
		return false, err
	}
	return true, f.SetCellStyle(sheet, cell, cell, id)
}

func setStatementHoursFont(f *excelize.File, sheet string, row int) (bool, error) {
	cell := fmt.Sprintf("F%d", row)
	id, err := f.GetCellStyle(sheet, cell)
	if err != nil {
		return false, err
	}
	style, err := f.GetStyle(id)
	if err != nil {
		return false, err
	}
	if style.Font == nil {
		style.Font = &excelize.Font{}
	}
	font := style.Font
	if style.Alignment == nil {
		style.Alignment = &excelize.Alignment{}
	}
	if font.Family == "Arial" && font.Size == 8 && !font.Bold &&
		style.Alignment.Horizontal == "center" && style.Alignment.Vertical == "center" {
		return false, nil
	}
	style.Alignment.Horizontal, style.Alignment.Vertical = "center", "center"
	font.Family, font.Size, font.Bold = "Arial", 8, false
	id, err = f.NewStyle(style)
	if err != nil {
		return false, err
	}
	return true, f.SetCellStyle(sheet, cell, cell, id)
}

func StatementDownloadBytes(raw []byte) ([]byte, error) {
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheet := f.GetSheetName(0)
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, err
	}
	// После заголовков и работ идут три пустые строки, затем подписи.
	end := 13
	for end < len(rows) && len(rows[end]) > 1 && rows[end][1] != "" {
		end++
	}
	changed := false
	if len(rows) >= 12 && len(rows[11]) >= 6 && strings.TrimSpace(rows[11][5]) == "Примечание" {
		if err := setStatementHoursHeader(f, sheet); err != nil {
			return nil, err
		}
		changed = true
		for i := 13; i < end; i++ {
			row := rows[i]
			if len(row) < 5 || strings.Contains(row[0], ".") || !strings.HasSuffix(strings.TrimSpace(row[4]), "чел. час") || (len(row) > 5 && row[5] != "") {
				continue
			}
			hours, err := strconv.ParseFloat(strings.ReplaceAll(statementHours(row), ",", "."), 64)
			if err != nil {
				return nil, err
			}
			if err := f.SetCellValue(sheet, fmt.Sprintf("F%d", i+1), hours); err != nil {
				return nil, err
			}
			if err := f.SetCellStr(sheet, fmt.Sprintf("E%d", i+1), ""); err != nil {
				return nil, err
			}
			if _, err := setStatementHoursFont(f, sheet, i+1); err != nil {
				return nil, err
			}
		}
	} else {
		for i := 13; i < end; i++ {
			if len(rows[i]) < 6 || strings.Contains(rows[i][0], ".") {
				continue
			}
			if _, err := strconv.ParseFloat(strings.ReplaceAll(rows[i][5], ",", "."), 64); err != nil {
				continue
			}
			updated, err := setStatementHoursFont(f, sheet, i+1)
			if err != nil {
				return nil, err
			}
			changed = changed || updated
		}
	}
	// новый код chat: дополняем объединения в ранее сохранённых ведомостях.
	merges, err := f.GetMergeCells(sheet)
	if err != nil {
		return nil, err
	}
	mergedEnd := make(map[string]string, len(merges))
	for _, m := range merges {
		mergedEnd[m.GetStartAxis()] = m.GetEndAxis()
	}
	for i := end + 3; i < len(rows); i++ {
		if len(rows[i]) > 1 && (rows[i][1] != "" || (len(rows[i]) > 5 && rows[i][5] != "")) {
			start, finish := fmt.Sprintf("B%d", i+1), fmt.Sprintf("D%d", i+1)
			if mergedEnd[start] != finish {
				if err := f.MergeCell(sheet, start, finish); err != nil {
					return nil, err
				}
				changed = true
			}
		}
		for _, col := range []int{1, 5} {
			if len(rows[i]) <= col || rows[i][col] == "" {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(col+1, i+1)
			updated, err := setStatementSignerFont(f, sheet, cell)
			if err != nil {
				return nil, err
			}
			changed = changed || updated
		}
	}
	if !changed {
		return raw, nil
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func statementWorkshopWorkbook(docs []models.WorkStatementDocument) ([]byte, error) {
	dst := excelize.NewFile()
	defer dst.Close()
	used := make(map[string]bool) // новый код chat: одинаковые номера различаем в пределах цеха
	for i, doc := range docs {
		base := "Без позиции"
		if doc.Kind == "position" {
			number, _, _ := strings.Cut(doc.PositionLabel, " · ")
			if name := statementFilePart(strings.ReplaceAll(number, "/", "-"), 31); name != "" {
				base = name
			}
		}
		target := base
		for n := 2; used[strings.ToLower(target)]; n++ {
			suffix := fmt.Sprintf(" (%d)", n)
			target = statementFilePart(base, 31-len(suffix)) + suffix
		}
		used[strings.ToLower(target)] = true
		var err error
		if i == 0 {
			err = dst.SetSheetName(dst.GetSheetName(0), target)
		} else {
			_, err = dst.NewSheet(target)
		}
		if err != nil {
			return nil, err
		}
		src, err := excelize.OpenReader(bytes.NewReader(doc.Workbook))
		if err != nil {
			return nil, err
		}
		err = copyStatementPrintArea(src, dst, target)
		src.Close()
		if err != nil {
			return nil, err
		}
	}
	buf, err := dst.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func copyStatementPrintArea(src, dst *excelize.File, target string) error {
	sheet := src.GetSheetName(0)
	var lastRow, lastCol int
	for _, name := range src.GetDefinedName() {
		if name.Scope != sheet {
			continue
		}
		_, ref, ok := strings.Cut(name.RefersTo, "!")
		if !ok {
			continue
		}
		if name.Name == "_xlnm.Print_Area" {
			_, end, _ := strings.Cut(ref, ":")
			var err error
			lastCol, lastRow, err = excelize.CellNameToCoordinates(strings.ReplaceAll(end, "$", ""))
			if err != nil {
				return err
			}
		}
		if name.Name == "_xlnm.Print_Area" || name.Name == "_xlnm.Print_Titles" {
			name.Scope = target
			name.RefersTo = "'" + strings.ReplaceAll(target, "'", "''") + "'!" + ref
			if err := dst.SetDefinedName(&name); err != nil {
				return err
			}
		}
	}
	if lastRow == 0 {
		return errors.New("В сохранённой ведомости не задана область печати")
	}
	layout, err := src.GetPageLayout(sheet)
	if err != nil {
		return err
	}
	if err = dst.SetPageLayout(target, &layout); err != nil {
		return err
	}
	margins, err := src.GetPageMargins(sheet)
	if err != nil {
		return err
	}
	if err = dst.SetPageMargins(target, &margins); err != nil {
		return err
	}
	props, err := src.GetSheetProps(sheet)
	if err != nil {
		return err
	}
	if err = dst.SetSheetProps(target, &props); err != nil {
		return err
	}
	for c := 1; c <= lastCol; c++ {
		col, _ := excelize.ColumnNumberToName(c)
		width, err := src.GetColWidth(sheet, col)
		if err != nil {
			return err
		}
		if err = dst.SetColWidth(target, col, col, width); err != nil {
			return err
		}
	}
	styles := map[int]int{0: 0}
	for r := 1; r <= lastRow; r++ {
		height, err := src.GetRowHeight(sheet, r)
		if err != nil {
			return err
		}
		if err = dst.SetRowHeight(target, r, height); err != nil {
			return err
		}
		for c := 1; c <= lastCol; c++ {
			cell, _ := excelize.CoordinatesToCellName(c, r)
			value, err := src.GetCellValue(sheet, cell, excelize.Options{RawCellValue: true})
			if err != nil {
				return err
			}
			if value != "" {
				typ, err := src.GetCellType(sheet, cell)
				if err != nil {
					return err
				}
				if typ == excelize.CellTypeNumber || typ == excelize.CellTypeUnset {
					n, err := strconv.ParseFloat(value, 64)
					if err != nil {
						return err
					}
					err = dst.SetCellValue(target, cell, n)
					if err != nil {
						return err
					}
				} else if err = dst.SetCellStr(target, cell, value); err != nil {
					return err
				}
			}
			old, err := src.GetCellStyle(sheet, cell)
			if err != nil {
				return err
			}
			id, ok := styles[old]
			if !ok {
				style, err := src.GetStyle(old)
				if err != nil {
					return err
				}
				id, err = dst.NewStyle(style)
				if err != nil {
					return err
				}
				styles[old] = id
			}
			if id != 0 {
				if err = dst.SetCellStyle(target, cell, cell, id); err != nil {
					return err
				}
			}
		}
	}
	merges, err := src.GetMergeCells(sheet)
	if err != nil {
		return err
	}
	for _, m := range merges {
		if err = dst.MergeCell(target, m.GetStartAxis(), m.GetEndAxis()); err != nil {
			return err
		}
	}
	return nil
}
