// новый код chat: печатная форма приложения № 12.
package service

import (
	"bytes"
	_ "embed"
	"fmt"
	"github.com/xuri/excelize/v2"
	"project/internal/models"
	"strings"
	"time"
	"unicode"
)

//go:embed templates/transfer_act.xlsx
var transferTemplate []byte

func transferPlural(n int64, forms string) string {
	f := strings.Fields(forms)
	if n%100 < 11 || n%100 > 14 {
		switch n % 10 {
		case 1:
			return f[0]
		case 2, 3, 4:
			return f[1]
		}
	}
	return f[2]
}
func transferMoneyWords(amount int64) string {
	units := strings.Fields("ноль один два три четыре пять шесть семь восемь девять десять одиннадцать двенадцать тринадцать четырнадцать пятнадцать шестнадцать семнадцать восемнадцать девятнадцать")
	tens := strings.Fields("двадцать тридцать сорок пятьдесят шестьдесят семьдесят восемьдесят девяносто")
	hundreds := strings.Fields("сто двести триста четыреста пятьсот шестьсот семьсот восемьсот девятьсот")
	scales := []string{"", "тысяча тысячи тысяч", "миллион миллиона миллионов", "миллиард миллиарда миллиардов", "триллион триллиона триллионов", "квадриллион квадриллиона квадриллионов"}
	rub := amount / 100
	words := []string{}
	for rest, index := rub, 0; rest > 0; rest, index = rest/1000, index+1 {
		part := rest % 1000
		if part == 0 {
			continue
		}
		group := []string{}
		if part >= 100 {
			group = append(group, hundreds[part/100-1])
		}
		n := part % 100
		if n >= 20 {
			group = append(group, tens[n/10-2])
			n %= 10
		}
		if n > 0 {
			word := units[n]
			if index == 1 && n == 1 {
				word = "одна"
			}
			if index == 1 && n == 2 {
				word = "две"
			}
			group = append(group, word)
		}
		if index > 0 {
			group = append(group, transferPlural(part, scales[index]))
		}
		words = append(group, words...)
	}
	if rub == 0 {
		words = append(words, "ноль")
	}
	words = append(words, transferPlural(rub, "рубль рубля рублей"), fmt.Sprintf("%02d", amount%100), transferPlural(amount%100, "копейка копейки копеек"))
	out := []rune(strings.Join(words, " "))
	out[0] = unicode.ToUpper(out[0])
	return string(out)
}
func TransferExcel(d models.TransferAct) ([]byte, error) {
	f, err := excelize.OpenReader(bytes.NewReader(transferTemplate))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheet := f.GetSheetName(0)
	date, err := time.Parse("2006-01-02", d.Date)
	if err != nil {
		return nil, err
	}
	period, err := time.Parse("2006-01", d.Period)
	if err != nil {
		return nil, err
	}
	months := strings.Fields("январь февраль март апрель май июнь июль август сентябрь октябрь ноябрь декабрь")
	suffix := fmt.Sprintf(" за %s %d г.", months[period.Month()-1], period.Year())
	if err := CalculateTransferWork(&d); err != nil {
		return nil, err
	} // новый код chat
	groups := d.WorkRows
	numbers := []string{}
	for _, s := range d.Sources {
		numbers = append(numbers, s.Number)
	}
	delta := len(groups) - 1
	if delta < 0 {
		return nil, fmt.Errorf("Выберите акты выполненных работ")
	}
	for i := 1; i <= delta; i++ {
		if err = f.DuplicateRowTo(sheet, 17, 17+i); err != nil {
			return nil, err
		}
	}
	put := func(col string, row int, v any) {
		if err == nil {
			err = f.SetCellValue(sheet, fmt.Sprintf("%s%d", col, row), v)
		}
	}
	put("M", 3, d.Basis)
	put("B", 7, fmt.Sprintf("Акт выполненных работ № %d от %s г.", d.Number, date.Format("02.01.2006")))
	put("F", 9, d.Contractor)
	put("F", 11, d.Customer)
	put("F", 13, d.Basis)
	for i, g := range groups {
		r := 17 + i
		put("B", r, i+1)
		put("D", r, d.WorkDescription+suffix)
		put("U", r, float64(g.Hours)/100)
		put("X", r, "чел-час")
		put("Z", r, float64(g.Rate)/100)
		put("AD", r, float64(g.Labor)/100)
	}
	// новый код chat: при отсутствии материалов итоги следуют сразу за работами.
	if d.Materials > 0 {
		put("B", 18+delta, len(groups)+1)
		put("D", 18+delta, "Материалы подрядчика"+suffix)
		put("AD", 18+delta, float64(d.Materials)/100)
	} else {
		if removeErr := f.RemoveRow(sheet, 18+delta); removeErr != nil {
			return nil, removeErr
		}
		// новый код chat: замыкаем таблицу под последней работой по всей ширине B:AG.
		for col := 2; col <= 33; col++ {
			cell, _ := excelize.CoordinatesToCellName(col, 17+delta)
			id, e := f.GetCellStyle(sheet, cell)
			if e != nil {
				return nil, e
			}
			style, e := f.GetStyle(id)
			if e != nil {
				return nil, e
			}
			borders := style.Border[:0]
			for _, border := range style.Border {
				if border.Type != "bottom" {
					borders = append(borders, border)
				}
			}
			style.Border = append(borders, excelize.Border{Type: "bottom", Style: 1, Color: "000000"})
			id, e = f.NewStyle(style)
			if e != nil {
				return nil, e
			}
			if e = f.SetCellStyle(sheet, cell, cell, id); e != nil {
				return nil, e
			}
		}
		delta--
	}
	put("AD", 19+delta, float64(d.Total)/100)
	// новый код chat: после перестановки строк сохраняем формулу часов на ставку.
	for i := range groups {
		r := 17 + i
		if err == nil {
			err = f.SetCellFormula(sheet, fmt.Sprintf("AD%d", r), fmt.Sprintf("ROUND(U%d*Z%d,2)", r, r))
		}
	}
	put("AD", 20+delta, float64(d.VAT)/100)
	put("B", 22+delta, "Всего оказано услуг на сумму")
	put("J", 22+delta, float64(d.Total)/100)
	put("B", 23+delta, d.Words)
	put("B", 25+delta, "Акты о приёмке выполненных работ № "+strings.Join(numbers, ", "))
	put("B", 33+delta, d.ContractorSigner)
	put("U", 33+delta, d.CustomerSigner)
	if err != nil {
		return nil, err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
