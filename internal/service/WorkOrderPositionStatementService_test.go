// --------- новый код chat: заполнение ведомости, исключение учтённых и сохранение шаблона
package service

import (
	"archive/zip" // новый код chat
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/xuri/excelize/v2"
	"project/internal/models" // новый код chat
	"strings"
	"testing"
)

// новый код chat: отдельные файлы ZIP, одинаковые номера в разных блоках, дробные часы.
func checkSignerMerge(t *testing.T, file *excelize.File, sheet string, row int) {
	t.Helper()
	merges, err := file.GetMergeCells(sheet)
	if err != nil {
		t.Fatal(err)
	}
	start, end := fmt.Sprintf("B%d", row), fmt.Sprintf("D%d", row)
	for _, m := range merges {
		if m.GetStartAxis() == start && m.GetEndAxis() == end {
			return
		}
	}
	t.Fatalf("missing signer merge %s:%s on %s", start, end, sheet)
}

func TestAllWorkPositionStatements(t *testing.T) {
	f := newWorkFixture(t)
	if _, err := BuildAllWorkOrderPositionStatements(f.db, f.a.ID, f.book.ID); err == nil {
		t.Fatal("empty export accepted")
	}
	// новый код chat: одинаковые номера позиций в разных цехах получают разные подписи.
	settings := []models.WorkshopStatementSigners{
		{Approver: models.StatementSigner{Position: "Руководитель первого цеха", Name: "И. И. Иванов"}, Signers: []models.StatementSigner{{Position: "Механик первого цеха", Name: "А. А. Андреев"}}},
		{Approver: models.StatementSigner{Position: "Руководитель второго цеха", Name: "С. С. Сергеев"}, Signers: []models.StatementSigner{{Position: "Мастер второго цеха", Name: "П. П. Павлов"}, {Position: "Механик второго цеха", Name: "Ю. Ю. Юрьев"}}},
	}
	for i, shop := range []*models.AgreementWorkshop{&f.shop, &f.other} {
		shop.StatementSigners = &settings[i]
		if err := f.db.Save(shop).Error; err != nil {
			t.Fatal(err)
		}
	}
	b := models.AgreementWorkBlock{AgreementID: f.a.ID, WorkshopID: f.other.ID, Name: "Блок 2", NameKey: "блок 2"}
	f.db.Create(&b)
	p := models.AgreementWorkPosition{AgreementID: f.a.ID, BlockID: b.ID, Number: f.position.Number, Name: "Вторая позиция"}
	f.db.Create(&p)
	in := f.input()
	in.Tasks[0].Materials = nil
	second := in.Tasks[0]
	second.PositionID = p.ID
	second.Name = "Вторая работа"
	second.Hours = "1.25"
	marked := in.Tasks[0]
	marked.Name = "Не выгружать"
	marked.Accounted = true
	in.Tasks = append(in.Tasks, marked)
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	in.WorkshopID = f.other.ID
	in.Tasks = []WorkTaskInput{second}
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	fout, err := BuildAllWorkOrderPositionStatements(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(fout), int64(len(fout)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 2 {
		t.Fatal("wrong file count", len(archive.File))
	}
	for i, entry := range archive.File {
		if i == 1 && entry.Name != "Ведомость объемов работ Б2 поз.1013 Вторая позиция.xlsx" {
			t.Fatal(entry.Name)
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		file, err := excelize.OpenReader(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if len(file.GetSheetList()) != 1 {
			t.Fatal("expected one sheet")
		}
		sheet := file.GetSheetName(0)
		name, _ := file.GetCellValue(sheet, "B14")
		hours, _ := file.GetCellValue(sheet, "F14")
		if i == 0 && (name != "Монтаж" || hours != "12") {
			t.Fatal(name, hours)
		}
		if i == 1 && (name != "Вторая работа" || hours != "1.25") {
			t.Fatal(name, hours)
		}
		checkStatementTableEnd(t, file, 1, &settings[i]) // новый код chat: берём подписи именно этого цеха
		rows, _ := file.GetRows(sheet)
		for _, row := range rows {
			if strings.Contains(strings.Join(row, " "), "Не выгружать") {
				t.Fatal("accounted included")
			}
		}
	}
}

// новый код chat: ведомость «Нет» содержит только неучтённые работы выбранного блока без позиции.
func TestWorkBlockStatement(t *testing.T) {
	f := newWorkFixture(t)
	in := f.input()
	in.Tasks[0].Materials = nil
	noPosition := in.Tasks[0]
	noPosition.PositionID = 0
	noPosition.BlockID = f.position.BlockID
	noPosition.Name = "Без позиции в блоке"
	unassigned := noPosition
	unassigned.BlockID = 0
	unassigned.Name = "Без блока"
	marked := noPosition
	marked.Accounted = true
	marked.Name = "Учтённая"
	in.Tasks = append(in.Tasks, noPosition, unassigned, marked)
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	file, err := BuildWorkOrderBlockStatement(f.db, f.a.ID, f.book.ID, f.position.BlockID)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	checkStatementTableEnd(t, file, 1, nil) // новый код chat
	sheet := file.GetSheetName(0)
	title, _ := file.GetCellValue(sheet, "A10")
	if strings.Contains(title, "Поз.") || strings.Contains(title, "Объект") || !strings.HasSuffix(title, "Блок.") {
		t.Fatal(title)
	}
	name, _ := file.GetCellValue(sheet, "B14")
	if name != noPosition.Name {
		t.Fatal(name)
	}
	name, _ = file.GetCellValue(sheet, "B15")
	if name != "" {
		t.Fatal("unexpected work", name)
	}
	if _, err := BuildWorkOrderBlockStatement(f.db, f.a.ID, f.book.ID, 99999); err == nil {
		t.Fatal("unknown block accepted")
	}
}

// новый код chat: строка предпросмотра и A10 скачанного снимка для каждой группы.
func TestStatementBuildingHeading(t *testing.T) {
	var block models.AgreementWorkBlock
	block.ID = 1
	var position models.AgreementWorkPosition
	position.ID, position.Number, position.Name = 1, "132/7", "Насос"
	shop := models.AgreementWorkshop{Name: "Цех 1"}
	for _, name := range []string{"зд.623А", "зд 623А", "ЗД. 623А", "Зд623А", "Блок № зД. № 623А."} {
		block.Name = name
		const want = `ГМЗ ПАО "ППГХО". Зд. 623А. Цех № 1. Насос. Поз. № 132/7.`
		if got := statementHeading(position, block, shop); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}

func TestStatementGroupHeading(t *testing.T) {
	f := newWorkFixture(t)
	if err := f.db.AutoMigrate(&models.WorkStatementDocument{}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&f.shop).Update("name", "Цех № 2.").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&models.AgreementWorkBlock{}).Where("id=?", f.position.BlockID).Update("name", "№  7.").Error; err != nil {
		t.Fatal(err)
	}
	in := f.input()
	loose := in.Tasks[0]
	loose.PositionID, loose.BlockID, loose.Materials = 0, f.position.BlockID, nil
	in.Tasks = append(in.Tasks, loose)
	loose.BlockID = 0
	in.Tasks = append(in.Tasks, loose)
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	const blockHeading = `ГМЗ ПАО "ППГХО". Зд. 622. Цех № 2. Блок № 7.`
	for _, tc := range []struct {
		kind string
		id   uint
		want string
	}{
		{"position", f.position.ID, blockHeading + " Объект. Поз. № 1013."}, {"block", f.position.BlockID, blockHeading}, {"shop", f.shop.ID, "Зд. 622. Цех № 2."},
	} {
		doc := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, SourceID: tc.id, Kind: tc.kind}
		if err := SaveStatementDocument(f.db, &doc, false); err != nil {
			t.Fatal(err)
		}
		var rows [][]string
		if err := json.Unmarshal([]byte(doc.Sheet), &rows); err != nil {
			t.Fatal(err)
		}
		raw, err := StatementDownloadBytes(doc.Workbook)
		if err != nil {
			t.Fatal(err)
		}
		book, err := excelize.OpenReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		got, err := book.GetCellValue(book.GetSheetName(0), "A10")
		book.Close()
		if err != nil || got != tc.want || rows[9][0] != got {
			t.Fatalf("%s: Excel=%q, снимок=%q, ошибка=%v", tc.kind, got, rows[9][0], err)
		}
		if tc.kind == "shop" {
			rows[9][0] = `ГМЗ ПАО "ППГХО". ` + got
			data, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			doc.Sheet = string(data)
			if err := f.db.Model(&doc).Update("sheet", doc.Sheet).Error; err != nil {
				t.Fatal(err)
			}
			if status, err := StatementSourceStatus(f.db, &doc); err != nil || status != "changed" {
				t.Fatal(status, err)
			}
			if err := SaveStatementDocument(f.db, &doc, true); err != nil {
				t.Fatal(err)
			}
			if status, err := StatementSourceStatus(f.db, &doc); err != nil || status != "current" {
				t.Fatal(status, err)
			}
		}
	}
}

func TestWorkPositionStatement(t *testing.T) {
	f := newWorkFixture(t)
	in := f.input()
	in.Tasks[0].Materials[0].Quantity = "1.125" // новый код chat: два списания под одной работой
	second := in.Tasks[0]
	second.Quantity = "1.25"
	second.Hours = ""
	marked := second
	marked.Accounted = true
	marked.Name = "Учтённая работа"
	in.Tasks = append(in.Tasks, second, marked)
	for i := 0; i < 10; i++ {
		task := second
		task.Materials = nil
		task.Name = fmt.Sprintf("Работа %02d", i)
		in.Tasks = append(in.Tasks, task)
	}
	// новый код chat: у одиннадцатой работы десять материалов, включая номера 11.1 и 11.10.
	last := &in.Tasks[len(in.Tasks)-1]
	last.Materials = append(last.Materials, second.Materials[0])
	for i := 1; i < 10; i++ {
		m := f.material
		m.ID = 0
		m.Name = fmt.Sprintf("Материал %02d", i)
		m.NameKey = strings.ToLower(m.Name)
		if err := f.db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Create(&models.WarehouseReceipt{MaterialID: m.ID, Date: f.day.Date, QuantityThousandths: 1000}).Error; err != nil {
			t.Fatal(err)
		}
		last.Materials = append(last.Materials, WorkMaterialInput{MaterialID: m.ID, Quantity: "1"})
	}
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	file, err := BuildWorkOrderPositionStatement(f.db, f.a.ID, f.book.ID, f.position.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	buffer, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	check, err := excelize.OpenReader(bytes.NewReader(buffer.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	sheet := check.GetSheetName(0)
	value := func(cell string) string {
		v, e := check.GetCellValue(sheet, cell)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if v := value("A9"); v != "ВЕДОМОСТЬ ОБЪЕМОВ РАБОТ от 29.02.2028г." {
		t.Fatal(v)
	}
	if v := value("A10"); v != `ГМЗ ПАО "ППГХО". Зд. 622. Цех № 1. Блок. Объект. Поз. № 1013.` {
		t.Fatal(v)
	}
	if value("B14") != "Монтаж" || value("D14") != "3.75" || value("E14") != "" || value("F14") != "12" || value("F12") != statementHoursHeader {
		t.Fatal("wrong totals", value("B14"), value("D14"), value("E14"), value("F14"))
	}
	if value("B15") != f.material.Name || value("D15") != "2.25" || value("E15") != "" || value("F15") != "Материалы заказчика" || value("A14") != "1" || value("A15") != "1.1" || value("A16") != "2" {
		t.Fatal("material row", value("B15"), value("D15"), value("E15"), value("F15"), value("A16"))
	}
	checkHoursFont(t, check, sheet)
	styleID, err := check.GetCellStyle(sheet, "F15") // новый код chat
	if err != nil {
		t.Fatal(err)
	}
	style, err := check.GetStyle(styleID)
	if err != nil || style.Font == nil || style.Font.Size != 8 || style.Font.Bold {
		t.Fatal("material note font", style, err)
	}
	for i := 1; i <= 10; i++ {
		cell := fmt.Sprintf("A%d", 25+i)
		if value(cell) != fmt.Sprintf("11.%d", i) {
			t.Fatalf("%s: %s", cell, value(cell))
		}
	}
	checkStatementTableEnd(t, check, 22, nil) // новый код chat: работа и материалы входят в область печати
	rows, _ := check.GetRows(sheet)
	for _, row := range rows {
		if strings.Contains(strings.Join(row, " "), "Учтённая работа") {
			t.Fatal("accounted work exported")
		}
	}
	if _, err := BuildWorkOrderPositionStatement(f.db, f.a.ID+99, f.book.ID, f.position.ID); err == nil {
		t.Fatal("foreign book")
	}
	if _, err := BuildWorkOrderPositionStatement(f.db, f.a.ID, f.book.ID, 0); err == nil {
		t.Fatal("virtual position")
	}
}

// новый код chat: окончание таблицы определяется числом выгруженных работ.
func TestWorkPositionStatementTemplateRowCount(t *testing.T) {
	for _, count := range []int{0, 2, 9} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			f := newWorkFixture(t)
			if count > 0 {
				in := f.input()
				task := in.Tasks[0]
				task.Materials = nil
				in.Tasks = nil
				for i := 0; i < count; i++ {
					task.Name = fmt.Sprintf("Работа %d", i+1)
					in.Tasks = append(in.Tasks, task)
				}
				if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
					t.Fatal(err)
				}
			}
			file, err := BuildWorkOrderPositionStatement(f.db, f.a.ID, f.book.ID, f.position.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			checkStatementTableEnd(t, file, count, nil)
		})
	}
}

// новый код chat: при повторной выгрузке книги меняются состав и порядок подписантов.
func TestWorkPositionStatementCurrentSigners(t *testing.T) {
	f := newWorkFixture(t)
	in := f.input()
	in.Tasks[0].Materials = nil
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	many := &models.WorkshopStatementSigners{Approver: models.StatementSigner{Position: "Управляющий", Name: "А. Б. Орлов"}}
	for i := 0; i < 6; i++ {
		many.Signers = append(many.Signers, models.StatementSigner{Position: fmt.Sprintf("Должность %d", i+1), Name: fmt.Sprintf("Подписант %d", i+1)})
	}
	cases := []*models.WorkshopStatementSigners{many, {Approver: many.Approver, Signers: []models.StatementSigner{many.Signers[4], many.Signers[1]}}, {}}
	for _, settings := range cases {
		f.shop.StatementSigners = settings
		if err := f.db.Save(&f.shop).Error; err != nil {
			t.Fatal(err)
		}
		file, err := BuildWorkOrderPositionStatement(f.db, f.a.ID, f.book.ID, f.position.ID)
		if err != nil {
			t.Fatal(err)
		}
		checkStatementTableEnd(t, file, 1, settings)
		file.Close()
	}
}

// новый код chat: проверяем видимые границы, состав подписантов, объединения и параметры печати.
func checkStatementTableEnd(t *testing.T, file *excelize.File, count int, settings *models.WorkshopStatementSigners) {
	t.Helper()
	sheet := file.GetSheetName(0)
	lastRow := 13 + count
	for _, col := range []string{"A", "B", "C", "D", "E", "F"} {
		for _, row := range []int{lastRow, lastRow + 1} {
			cell := fmt.Sprintf("%s%d", col, row)
			id, err := file.GetCellStyle(sheet, cell)
			if err != nil {
				t.Fatal(err)
			}
			style, err := file.GetStyle(id)
			if err != nil {
				t.Fatal(err)
			}
			bottom := false
			for _, border := range style.Border {
				if border.Style == 0 {
					continue
				}
				if row > lastRow {
					t.Fatalf("unexpected table border in %s", cell)
				}
				bottom = bottom || border.Type == "bottom"
			}
			if row == lastRow && !bottom {
				t.Fatalf("missing bottom border in %s", cell)
			}
		}
	}
	delta := count - 9
	if settings == nil {
		settings = &models.WorkshopStatementSigners{}
	}
	signers := settings.Signers
	if len(signers) == 0 {
		signers = make([]models.StatementSigner, 4)
	}
	wantCells := map[string]string{"A3": "УТВЕРЖДАЮ:", "A4": settings.Approver.Position, "A5": settings.Approver.Name, "A7": `"____" ________________ 202_ г.`}
	for i, signer := range signers {
		checkSignerMerge(t, file, sheet, 26+delta+i)
		wantCells[fmt.Sprintf("B%d", 26+delta+i)] = signer.Position
		wantCells[fmt.Sprintf("F%d", 26+delta+i)] = signer.Name
		for _, column := range []string{"B", "F"} { // новый код chat: обе ячейки каждой подписи
			cell := fmt.Sprintf("%s%d", column, 26+delta+i)
			id, err := file.GetCellStyle(sheet, cell)
			if err != nil {
				t.Fatal(err)
			}
			style, err := file.GetStyle(id)
			if err != nil || style.Font == nil || style.Font.Size != 9 {
				t.Fatalf("expected 9 pt in %s, style %v, error %v", cell, style, err)
			}
		}
	}
	for cell, want := range wantCells {
		if got, err := file.GetCellValue(sheet, cell); err != nil || got != want {
			t.Fatalf("signature %s: got %q, want %q (%v)", cell, got, want, err)
		}
	}
	rows, err := file.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		for _, cell := range row {
			for _, old := range []string{"Воробьев", "Р.А. Петров", "А.А. Дрягин", "И.П. Калинин", "М.Г. Смирнов"} {
				if strings.Contains(cell, old) {
					t.Fatalf("template signer %q remained in %q", old, cell)
				}
			}
		}
	}
	merges, err := file.GetMergeCells(sheet)
	if err != nil {
		t.Fatal(err)
	}
	wantMerges := map[string]bool{"A1:F1": true, "A9:F9": true, "A10:F10": true}
	signerDelta := len(signers) - 4
	lastTemplateMerge := 31 + delta + signerDelta
	wantMerges[fmt.Sprintf("B%d:D%d", lastTemplateMerge, lastTemplateMerge)] = true
	for i := range signers {
		row := 26 + delta + i
		wantMerges[fmt.Sprintf("B%d:D%d", row, row)] = true
	}
	for _, merge := range merges {
		key := merge.GetStartAxis() + ":" + merge.GetEndAxis()
		if !wantMerges[key] {
			t.Fatalf("unexpected merge %q", key)
		}
		delete(wantMerges, key)
	}
	if len(wantMerges) > 0 {
		t.Fatal("missing merges", wantMerges)
	}
	wantArea := fmt.Sprintf("'%s'!$A$1:$F$%d", sheet, 34+delta+signerDelta)
	wantTitles := fmt.Sprintf("'%s'!$13:$13", sheet)
	area, titles := false, false
	for _, name := range file.GetDefinedName() {
		if name.Scope == sheet {
			area = area || name.Name == "_xlnm.Print_Area" && name.RefersTo == wantArea
			titles = titles || name.Name == "_xlnm.Print_Titles" && name.RefersTo == wantTitles
		}
	}
	if !area || !titles {
		t.Fatal("incorrect print settings", file.GetDefinedName())
	}
}
