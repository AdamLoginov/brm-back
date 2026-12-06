// новый код chat: первый лист образца с динамическими разделами по позициям
package service

import (
	"bytes"
	_ "embed"
	"fmt"
	"github.com/xuri/excelize/v2"
	"project/internal/models"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed templates/completed_work_act.xlsx
var completedActTemplate []byte

// новый код chat: единый печатный реквизит заказчика для предпросмотра и Excel.
const CompletedActCustomer = `ПАО "ППГХО" ИНН 7530000048, КПП 75300210021, 674673, Забайкальский край, Краснокаменский район, г. Краснокаменск, пр-т Строителей, 11`

func CompletedActExcel(act models.CompletedWorkAct) ([]byte, error) {
	f, err := excelize.OpenReader(bytes.NewReader(completedActTemplate))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheet := f.GetSheetName(0)
	s := act.Snapshot
	check := func(e error) {
		if err == nil {
			err = e
		}
	}
	put := func(cell string, v any) { check(f.SetCellValue(sheet, cell, v)) }
	formula := func(cell, expr string) { check(f.SetCellFormula(sheet, cell, expr)) }
	date := func(raw string) string {
		d, e := time.Parse("2006-01-02", raw)
		if e != nil {
			return ""
		}
		return d.Format("02.01.2006")
	}
	n := len(s.Sections)
	if n == 0 {
		return nil, fmt.Errorf("В акте нет позиций")
	}
	for i := 1; i < n; i++ {
		check(f.DuplicateRowTo(sheet, 38, 38+2*i))
		check(f.DuplicateRowTo(sheet, 39, 39+2*i))
	}
	firstMat := 41 + 2*(n-1)
	for i := 1; i < len(s.Materials); i++ {
		check(f.DuplicateRowTo(sheet, firstMat, firstMat+i))
	}
	if len(s.Materials) == 0 {
		check(f.RemoveRow(sheet, firstMat))
	}
	// новый код chat: сначала материалы заказчика, затем подрядчика.
	materials := make([]models.ActMaterial, 0, len(s.Materials))
	for _, m := range s.Materials {
		if !m.IsContractor {
			materials = append(materials, m)
		}
	}
	customerCount := len(materials)
	for _, m := range s.Materials {
		if m.IsContractor {
			materials = append(materials, m)
		}
	}
	hasContractor := len(materials) > customerCount
	gap := 0
	if hasContractor {
		if customerCount > 0 {
			check(f.DuplicateRowTo(sheet, firstMat-1, firstMat+customerCount))
			gap = 1
		}
		put(fmt.Sprintf("A%d", firstMat+customerCount+gap-1), "Материалы подрядчика")
	}
	totals := firstMat + len(materials) + gap
	laborRow := totals + 5
	if hasContractor {
		check(f.DuplicateRowTo(sheet, totals+4, laborRow))
		laborRow++
	}
	paymentRow := laborRow + 1
	signerRow := paymentRow + 1
	// новый код chat: для пустой роли в печатной форме остаётся место для подписи.
	signatureRows := max(1, len(s.Signatures.Passed)) + max(1, len(s.Signatures.Accepted))
	for i := 1; i < signatureRows; i++ {
		check(f.DuplicateRowTo(sheet, signerRow, signerRow+i))
	}
	put("G2", "к Договору № "+s.Contract)
	put("C9", CompletedActCustomer)
	check(f.SetRowHeight(sheet, 9, 36)) // новый код chat: место для переноса адреса в объединённой C9:M9
	put("C13", s.Construction)
	put("C15", s.Object)
	put("O17", s.Contract)
	// новый код chat: настоящая дата Excel с исходным оформлением ячейки.
	if s.ContractDate == nil || *s.ContractDate == "" {
		put("O18", nil)
	} else {
		d, e := time.Parse("2006-01-02", *s.ContractDate)
		if e != nil {
			return nil, e
		}
		styleID, e := f.GetCellStyle(sheet, "O18")
		if e != nil {
			return nil, e
		}
		style, e := f.GetStyle(styleID)
		if e != nil {
			return nil, e
		}
		format := "dd.mm.yyyy"
		style.NumFmt, style.CustomNumFmt = 0, &format
		styleID, e = f.NewStyle(style)
		if e != nil {
			return nil, e
		}
		put("O18", d)
		check(f.SetCellStyle(sheet, "O18", "O18", styleID))
	}
	// новый код chat: месяц и год в заголовке печатной формы.
	period, errPeriod := time.Parse("2006-01", act.Period)
	if errPeriod != nil {
		return nil, errPeriod
	}
	months := [...]string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}
	put("E23", fmt.Sprintf("АКТ № %s за %s %dг.", act.Number, months[period.Month()-1], period.Year()))
	put("N23", act.Number)
	put("O23", date(s.Date))
	put("P23", date(s.From))
	put("Q23", date(s.To))
	var hours, amounts []string
	for i, sec := range s.Sections {
		row := 39 + 2*i
		// новый код chat: у группы без позиции печатаем только название блока или цеха.
		name := sec.Name
		if !strings.HasPrefix(name, "Поз. ") {
			for _, suffix := range []string{" · Без позиции", " · Без блока и позиции"} {
				if strings.HasSuffix(name, suffix) {
					name = strings.TrimSuffix(name, suffix)
					break
				}
			}
		}
		put(fmt.Sprintf("A%d", row-1), fmt.Sprintf("Раздел %d. %s", i+1, name))
		put(fmt.Sprintf("A%d", row), i+1)
		text := strings.Join(sec.Works, "; ")
		put(fmt.Sprintf("D%d", row), text)
		put(fmt.Sprintf("G%d", row), "чел. час")
		put(fmt.Sprintf("I%d", row), float64(sec.Hours)/100)
		put(fmt.Sprintf("J%d", row), float64(s.Rate)/100)
		formula(fmt.Sprintf("K%d", row), fmt.Sprintf("ROUND(I%d*J%d,2)", row, row))
		hours = append(hours, fmt.Sprintf("I%d", row))
		amounts = append(amounts, fmt.Sprintf("K%d", row))
		check(f.SetRowHeight(sheet, row, float64(min(409, 28+14*(utf8.RuneCountInString(text)/45)))))
	}
	for i, m := range materials {
		row := firstMat + i
		if m.IsContractor {
			row += gap
		}
		put(fmt.Sprintf("A%d", row), i+1)
		put(fmt.Sprintf("C%d", row), m.Number)
		text := m.Name + " (" + strings.Join(m.Points, "; ") + ")"
		put(fmt.Sprintf("D%d", row), text)
		check(f.SetRowHeight(sheet, row, float64(min(409, 28+14*(utf8.RuneCountInString(text)/45)))))
		put(fmt.Sprintf("G%d", row), m.Unit)
		put(fmt.Sprintf("I%d", row), float64(m.Quantity)/1000)
		if m.Price != nil {
			put(fmt.Sprintf("J%d", row), float64(*m.Price)/100)
			formula(fmt.Sprintf("K%d", row), fmt.Sprintf("ROUND(I%d*J%d,2)", row, row))
		}
	}
	formula("D32", strings.Join(hours, "+"))
	// новый код chat: общий формат показывает дробные часы, сохраняя оформление шаблона.
	styleID, errStyle := f.GetCellStyle(sheet, "D32")
	if errStyle != nil {
		return nil, errStyle
	}
	hourStyle, errStyle := f.GetStyle(styleID)
	if errStyle != nil {
		return nil, errStyle
	}
	hourStyle.NumFmt, hourStyle.CustomNumFmt = 0, nil
	styleID, errStyle = f.NewStyle(hourStyle)
	if errStyle != nil {
		return nil, errStyle
	}
	check(f.SetCellStyle(sheet, "D32", "D32", styleID))
	formula("D31", fmt.Sprintf("K%d", laborRow))
	formula("D29", fmt.Sprintf("K%d", totals+1))
	if customerCount > 0 {
		formula(fmt.Sprintf("K%d", totals+4), fmt.Sprintf("SUM(K%d:K%d)", firstMat, firstMat+customerCount-1))
	} else {
		put(fmt.Sprintf("K%d", totals+4), 0)
	}
	payFormula := fmt.Sprintf("K%d", laborRow)
	if hasContractor {
		put(fmt.Sprintf("A%d", totals+4), "Материалы заказчика")
		put(fmt.Sprintf("A%d", totals+5), "Материалы подрядчика")
		formula(fmt.Sprintf("K%d", totals+5), fmt.Sprintf("SUM(K%d:K%d)", firstMat+customerCount+gap, totals-1))
		payFormula += fmt.Sprintf("+K%d", totals+5)
	}
	formula(fmt.Sprintf("K%d", laborRow), strings.Join(amounts, "+"))
	formula(fmt.Sprintf("K%d", paymentRow), payFormula)
	formula(fmt.Sprintf("K%d", totals+1), fmt.Sprintf("K%d+K%d", totals+4, paymentRow))
	// новый код chat: сохраняем порядок и объединения строки образца, роль пишем один раз.
	row := signerRow
	for _, group := range []struct {
		role   string
		people []models.StatementSigner
	}{
		{"Сдал:", s.Signatures.Passed}, {"Принял:", s.Signatures.Accepted},
	} {
		for i := 0; i < max(1, len(group.people)); i++ {
			role := ""
			var person models.StatementSigner
			if len(group.people) > 0 {
				person = group.people[i]
				if i == 0 {
					role = group.role
				}
			}
			put(fmt.Sprintf("C%d", row), role)
			put(fmt.Sprintf("D%d", row), person.Position)
			put(fmt.Sprintf("L%d", row), person.Name)
			lines := 0
			for _, line := range strings.Split(person.Position, "\n") {
				lines += 1 + utf8.RuneCountInString(line)/28
			}
			check(f.SetRowHeight(sheet, row, min(409, max(25.15, float64(lines*16+5)))))
			row++
		}
	}
	check(f.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Area", Scope: sheet, RefersTo: fmt.Sprintf("'%s'!$A$1:$Q$%d", sheet, row-1)}))
	if err != nil {
		return nil, err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
