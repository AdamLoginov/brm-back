package service

import (
	"fmt"
	"testing"

	"project/internal/models"
)

// Распределение ручного итога должно заполнить пропуски в самой книге.
func TestWorkLabelsDistribution(t *testing.T) {
	f := newWorkFixture(t)
	if err := models.InitWorkLabels(f.db); err != nil {
		t.Fatal(err)
	}
	in := f.input()
	item := in.Tasks[0]
	item.Materials, item.Quantity, item.Hours = nil, "8.334", "4"
	in.Tasks = []WorkTaskInput{item, item, item}
	in.Tasks[1].Quantity, in.Tasks[2].Quantity, in.Tasks[2].UnitID = "", "", 0
	shift, _, err := SaveWorkShift(f.db, f.a.ID, 0, in)
	if err != nil {
		t.Fatal(err)
	}
	var ids []uint
	if err := f.db.Model(&models.WorkOrderTask{}).Where("shift_id = ?", shift.ID).Order("id").Pluck("id", &ids).Error; err != nil || len(ids) != 3 {
		t.Fatal(ids, err)
	}
	total := int64(25000)
	edit := LabelEdit{BookID: f.book.ID, Tasks: ids, Name: "Монтаж", UnitID: f.unit.ID, Volume: &total}
	if err := SaveWorkLabel(f.db, f.a.ID, edit); err != nil {
		t.Fatal(err)
	}
	var first models.WorkOrderTask
	if err := f.db.First(&first, ids[0]).Error; err != nil {
		t.Fatal(err)
	}
	group := WorkTaskGroupInput{LabelID: first.LabelID}
	want := []int64{8334, 8333, 8333}
	for i, id := range ids {
		row := WorkTaskGroupRow{ID: id, ShiftID: shift.ID, Version: shift.Version}
		if i > 0 {
			row.Quantity = &want[i]
		}
		group.Rows = append(group.Rows, row)
	}
	if err := UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, group); err != nil {
		t.Fatal(err)
	}
	check := func(book WorkBookDetail, err error) {
		t.Helper()
		if err != nil || len(book.Shifts[0].Tasks) != 3 {
			t.Fatal(err)
		}
		for i, task := range book.Shifts[0].Tasks {
			if workQuantityThousandths(task.WorkOrderTask) != want[i] || task.UnitID != f.unit.ID {
				t.Fatal(i, task)
			}
		}
	}
	check(LoadWorkBook(f.db, f.a.ID, f.book.ID))
	check(loadReportBook(f.db, f.a.ID, f.book.ID))
}

// новый код chat: перенос, возврат, ручной объём и неизменность источника.
func TestWorkLabelsRefreshVolume(t *testing.T) {
	f := newWorkFixture(t)
	if err := models.InitWorkLabels(f.db); err != nil {
		t.Fatal(err)
	}
	in := f.input()
	in.Tasks[0].Materials = nil
	in.Tasks[0].UnitID, in.Tasks[0].Quantity = 0, ""
	shift, _, err := SaveWorkShift(f.db, f.a.ID, 0, in)
	if err != nil {
		t.Fatal(err)
	}
	var task models.WorkOrderTask
	if err := f.db.Where("shift_id = ?", shift.ID).First(&task).Error; err != nil {
		t.Fatal(err)
	}
	edit := LabelEdit{BookID: f.book.ID, Tasks: []uint{task.ID}, Name: "Ремонт", UnitID: f.unit.ID}
	if err := SaveWorkLabel(f.db, f.a.ID, edit); err != nil {
		t.Fatal(err)
	}
	in.Tasks[0].UnitID, in.Tasks[0].Quantity = f.unit.ID, "0.3"
	row, version, err := UpdateWorkTask(f.db, f.a.ID, task.ID, shift.Version, &in.Tasks[0], nil)
	if err != nil || row.ReportVolume != nil || workQuantityThousandths(row.WorkOrderTask) != 300 {
		t.Fatal(row, err)
	}
	// Старый служебный ноль должен исправиться уже при чтении.
	if err := f.db.Model(&task).Update("report_volume", 0).Error; err != nil {
		t.Fatal(err)
	}
	check := func(want int64) {
		t.Helper()
		book, err := loadReportBook(f.db, f.a.ID, f.book.ID)
		if err != nil || workQuantityThousandths(book.Shifts[0].Tasks[0].WorkOrderTask) != want {
			t.Fatal("Объём ведомости", want, err)
		}
		list, err := WorkLabels(f.db, f.a.ID)
		if err != nil || list[0].Places[0].Volume != want {
			t.Fatal("Объём перечня", list, err)
		}
	}
	check(300)
	in.Version = version
	in.Tasks[0].SourceID, in.Tasks[0].Quantity = task.ID, "0.45"
	if _, _, err := SaveWorkShift(f.db, f.a.ID, shift.ID, in); err != nil {
		t.Fatal(err)
	}
	check(450)
	if err := f.db.Model(&models.WorkOrderTask{}).Where("shift_id = ?", shift.ID).Updates(map[string]any{"report_volume": 0, "report_volume_manual": true}).Error; err != nil {
		t.Fatal(err)
	}
	check(0)
}

func TestWorkLabelsMonthly(t *testing.T) {
	f := newWorkFixture(t)
	if err := models.InitWorkLabels(f.db); err != nil {
		t.Fatal(err)
	}
	label, err := models.LabelFor(f.db, f.a.ID, "Вскрытие люка", f.unit.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, month := range []int{11, 12} {
		book := models.WorkOrderBook{AgreementID: f.a.ID, Year: 2003, Month: month}
		if err := f.db.Create(&book).Error; err != nil {
			t.Fatal(err)
		}
		day := models.WorkOrderDay{BookID: book.ID, Date: fmt.Sprintf("2003-%02d-01", month)}
		if err := f.db.Create(&day).Error; err != nil {
			t.Fatal(err)
		}
		shift := models.WorkOrderShift{DayID: day.ID, AgreementID: f.a.ID, WorkshopID: f.shop.ID, Number: 1}
		if err := f.db.Create(&shift).Error; err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			task := models.WorkOrderTask{Name: fmt.Sprintf("Люк %d",month), ShiftID: shift.ID, PositionID: f.position.ID, LabelID: label.ID, ReportUnit: f.unit.ID,
				UnitID: f.unit.ID, QuantityHundredths: 600, HoursHundredths: int64(month)*100, Accounted: i == 2}
			if err := f.db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	list, err := WorkLabels(f.db, f.a.ID)
	if err != nil || len(list) != 1 || len(list[0].Places) != 2 {
		t.Fatal(list, err)
	}
	for i, p := range list[0].Places {
		if len(p.SourceNames) != 1 || p.SourceNames[0] != fmt.Sprintf("Люк %d", p.Month) {
			t.Fatal(p.SourceNames)
		}
		if p.Year != 2003 || p.Month != 12-i || p.Entries != 3 || p.Excluded != 1 || p.KnownHours != 2 || p.Volume != 12000 || p.Hours != int64(p.Month)*200 {
			t.Fatal(p)
		}
	}
}

func TestWorkLabels(t *testing.T) {
	f := newWorkFixture(t)
	in := f.input()
	in.Tasks[0].Materials = nil
	in.Tasks = append(in.Tasks, in.Tasks[0])
	in.Tasks[1].Name = "Другая запись"
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, in); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&f.book).Update("year", 2001).Error; err != nil {
		t.Fatal(err)
	}
	if err := models.InitWorkLabels(f.db); err != nil {
		t.Fatal(err)
	}
	list, err := WorkLabels(f.db, f.a.ID)
	if err != nil || len(list) != 2 || list[0].Positions == "" {
		t.Fatal(list, err)
	}
	if len(list[0].Places) != 1 || list[0].Places[0].Hours != 1200 || list[0].Places[0].Volume != 2500 || list[0].Places[0].PositionID != f.position.ID {
		t.Fatal(list[0].Places)
	}
	read := func() []WorkTaskDetail {
		book, err := loadReportBook(f.db, f.a.ID, f.book.ID)
		if err != nil {
			t.Fatal(err)
		}
		return book.Shifts[0].Tasks
	}
	tasks := read()
	if len(tasks) != 2 {
		t.Fatal(tasks)
	}
	ids := []uint{tasks[0].ID, tasks[1].ID}
	edit := LabelEdit{BookID: f.book.ID, Tasks: ids, Detach: true}
	if err := SaveWorkLabel(f.db, f.a.ID, edit); err != nil {
		t.Fatal(err)
	}
	if err := models.InitWorkLabels(f.db); err != nil || len(read()) != 0 {
		t.Fatal("повторная миграция", err)
	}
	optional := LabelEdit{BookID: f.book.ID, Tasks: ids, Name: "Без единицы и объёма"}
	if err := SaveWorkLabel(f.db, f.a.ID, optional); err != nil {
		t.Fatal(err)
	}
	if rows := read(); len(rows) != 2 || rows[0].UnitID != 0 || workQuantityThousandths(rows[0].WorkOrderTask) != 0 || rows[0].HoursHundredths != 1200 {
		t.Fatal(rows)
	}
	if err := SaveWorkLabel(f.db, f.a.ID, edit); err != nil {
		t.Fatal(err)
	}
	volume := int64(12345)
	edit = LabelEdit{BookID: f.book.ID, Tasks: ids, Name: "Общая работа", Volume: &volume}
	if SaveWorkLabel(f.db, f.a.ID+1, edit) == nil {
		t.Fatal("чужой договор")
	}
	if err := SaveWorkLabel(f.db, f.a.ID, edit); err != nil {
		t.Fatal(err)
	}
	tasks = read()
	if tasks[0].Name != edit.Name || tasks[1].Name != edit.Name || *tasks[0].QuantityThousandths+*tasks[1].QuantityThousandths != volume {
		t.Fatal(tasks)
	}
	raw, err := LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	shift := raw.Shifts[0]
	name, unit := "Новая общая работа", f.unit.ID
	group := WorkTaskGroupInput{LabelID: tasks[0].LabelID, Name: &name, UnitID: &unit}
	for _, id := range ids {
		group.Rows = append(group.Rows, WorkTaskGroupRow{ID:id, ShiftID:shift.ID, Version:shift.Version})
	}
	if err := UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, group); err != nil {
		t.Fatal(err)
	}
	if renamed := read(); renamed[0].Name != name || renamed[1].UnitID != unit {
		t.Fatal(renamed)
	}
	first := read()[0]
	if first.ReportGroup == "" || first.ReportGroup != read()[1].ReportGroup {
		t.Fatal("Потеряна связь записей")
	}
	if err := SaveWorkLabel(f.db, f.a.ID, LabelEdit{BookID: f.book.ID, Tasks: ids[1:], Detach: true}); err != nil {
		t.Fatal(err)
	}
	second := LabelEdit{BookID: f.book.ID, Tasks: ids[1:], Name: name, UnitID: unit}
	if err := SaveWorkLabel(f.db, f.a.ID, second); err != nil {
		t.Fatal(err)
	}
	if read()[1].ReportGroup == first.ReportGroup {
		t.Fatal("Совпадение названий объединило разные работы")
	}
	attach := LabelEdit{BookID: f.book.ID, Tasks: ids[1:], TargetTaskID: first.ID, TargetGroup: first.ReportGroup}
	if SaveWorkLabel(f.db, f.a.ID, attach) == nil {
		t.Fatal("Допущено повторное распределение")
	}
	if err := SaveWorkLabel(f.db, f.a.ID, LabelEdit{BookID: f.book.ID, Tasks: ids[1:], Detach: true}); err != nil {
		t.Fatal(err)
	}
	stale := attach
	stale.TargetGroup = "другая группа"
	if SaveWorkLabel(f.db, f.a.ID, stale) == nil {
		t.Fatal("Не проверена группа назначения")
	}
	if err := SaveWorkLabel(f.db, f.a.ID, attach); err != nil {
		t.Fatal(err)
	}
	if joined := read(); len(joined) != 2 || joined[1].ReportGroup != first.ReportGroup || joined[1].Name != name || workQuantityThousandths(joined[1].WorkOrderTask) != 2500 {
		t.Fatal(joined)
	}
	raw, err = LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil || raw.Shifts[0].Tasks[1].Name != in.Tasks[1].Name {
		t.Fatal("изменился исходный текст", err)
	}
	// Изменение общего объёма не должно переписывать исходные записи.
	newTotal := int64(9001)
	group.LabelID = first.LabelID
	group.Report = &WorkGroupReport{Group: first.ReportGroup, Volume: &newTotal}
	for i := range group.Rows {
		group.Rows[i].Version = raw.Shifts[0].Version
	}
	name = "Исправленная работа"
	if err := UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, group); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after[0].Name != name || workQuantityThousandths(after[0].WorkOrderTask) != 4501 || workQuantityThousandths(after[1].WorkOrderTask) != 4500 {
		t.Fatal(after)
	}
	original, err := LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, task := range original.Shifts[0].Tasks {
		before := raw.Shifts[0].Tasks[i]
		if task.Name != before.Name || task.ReportGroup != first.ReportGroup || workQuantityThousandths(task.WorkOrderTask) != workQuantityThousandths(before.WorkOrderTask) {
			t.Fatal(task)
		}
	}
}
