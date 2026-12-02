// новый код chat: две работы одной смены и откат при ошибке второй строки
package service

import "testing"

func TestWorkTaskGroup(t *testing.T) {
	f := newWorkFixture(t)
	in := f.input()
	second := in.Tasks[0]
	second.Materials = nil
	in.Tasks = append(in.Tasks, second)
	shift, _, err := SaveWorkShift(f.db, f.a.ID, 0, in)
	if err != nil {
		t.Fatal(err)
	}
	book, err := LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	tasks := book.Shifts[0].Tasks
	name := "Новая работа"
	input := WorkTaskGroupInput{Name: &name, Rows: []WorkTaskGroupRow{{ID: tasks[0].ID, ShiftID: shift.ID, Version: shift.Version}, {ID: 999999, ShiftID: shift.ID, Version: shift.Version}}}
	if UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, input) == nil {
		t.Fatal("не обнаружена отсутствующая запись")
	}
	input.Rows[1].ID = tasks[1].ID
	if err := UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, input); err != nil {
		t.Fatal(err)
	}
	book, err = LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range book.Shifts[0].Tasks {
		if task.Name != name || task.UnitID != f.unit.ID {
			t.Fatal(task)
		}
	}
	if book.Shifts[0].Version != shift.Version+1 || len(book.Shifts[0].Tasks[0].Materials) != 1 {
		t.Fatal("изменились данные смены")
	}
	// новый код chat: оставить работы в блоке без позиции, затем вернуть позицию.
	input.Name = nil
	for i := range input.Rows {
		input.Rows[i].Version++
	}
	for _, location := range []WorkTaskGroupLocation{{BlockID: f.position.BlockID}, {PositionID: f.position.ID}, {}} {
		input.Location = &location
		if err := UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, input); err != nil {
			t.Fatal(err)
		}
		book, err = LoadWorkBook(f.db, f.a.ID, f.book.ID)
		if err != nil {
			t.Fatal(err)
		}
		wantBlock := location.BlockID
		if location.PositionID != 0 {
			wantBlock = f.position.BlockID
		}
		for i, task := range book.Shifts[0].Tasks {
			if task.PositionID != location.PositionID || task.BlockID != wantBlock || task.Name != name {
				t.Fatal(task)
			}
			input.Rows[i].Version++
		}
	}
	// новый код chat: точность объёма, явный ноль часов и независимость колонок.
	input.Location = nil
	q, h := int64(12345), int64(0)
	input.Rows[0].Quantity = &q
	input.Rows[1].Hours = &h
	if err := UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, input); err != nil {
		t.Fatal(err)
	}
	book, err = LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved := book.Shifts[0].Tasks
	if *saved[0].QuantityThousandths != q || saved[0].QuantityHundredths != 1234 || saved[0].HoursHundredths != tasks[0].HoursHundredths || saved[1].HoursNotSpecified || saved[1].HoursHundredths != 0 || *saved[1].QuantityThousandths != *tasks[1].QuantityThousandths {
		t.Fatal(saved)
	}
	// новый код chat: превышение остатка откатывает группу; отметка сохраняет списания.
	for i := range input.Rows {
		input.Rows[i].Version++
		input.Rows[i].Quantity = nil
		input.Rows[i].Hours = nil
	}
	a, b := int64(10000), int64(200000)
	input.MaterialID = f.material.ID
	input.Rows[0].Material = &a
	input.Rows[1].Material = &b
	if UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, input) == nil {
		t.Fatal("допущен перерасход")
	}
	b = 20000
	if err := UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, input); err != nil {
		t.Fatal(err)
	}
	for i := range input.Rows {
		input.Rows[i].Version++
		input.Rows[i].Material = nil
	}
	flag := true
	input.Accounted = &flag
	input.MaterialID = 0
	if err := UpdateWorkTaskGroup(f.db, f.a.ID, f.book.ID, input); err != nil {
		t.Fatal(err)
	}
	book, err = LoadWorkBook(f.db, f.a.ID, f.book.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, task := range book.Shifts[0].Tasks {
		if !task.Accounted || len(task.Materials) != 1 || task.Materials[0].QuantityThousandths != []int64{a, b}[i] {
			t.Fatal(task)
		}
	}
}
