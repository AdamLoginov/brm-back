// новый код chat: одиночное и массовое обновление, повторный запрос и сохранение цен.
package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/xuri/excelize/v2"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"project/internal/database"
	"project/internal/models"
	"project/internal/service"
)

func TestCompletedActRefresh(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "acts.db")), &gorm.Config{})
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(err)
	old := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = old; p, _ := db.DB(); p.Close() })
	check(db.AutoMigrate(&models.Agreement{}, &models.AgreementWorkshop{}, &models.WorkStatementDocument{}, &models.CompletedWorkAct{}, &models.ActSignerSettings{}, &models.WarehouseMaterial{}, &models.MeasurementUnit{}, &models.TransferAct{}, &models.TransferActLink{}, &models.TransferSignerSettings{}))
	a := models.Agreement{Name: "Договор"}
	check(db.Create(&a).Error)
	shop := models.AgreementWorkshop{AgreementID: a.ID, Name: "Цех"}
	check(db.Create(&shop).Error)
	sheet := func(hours string) string {
		rows := make([][]string, 13)
		rows = append(rows, []string{"1", "Монтаж", "м", "1", hours + " чел. час"}, []string{"1.1", "Кабель", "м", "2", "", "Материалы подрядчика"})
		b, e := json.Marshal(rows)
		check(e)
		return string(b)
	}
	var docs []models.WorkStatementDocument
	for i := 1; i <= 3; i++ {
		d := models.WorkStatementDocument{AgreementID: a.ID, BookID: uint(i), Kind: "shop", SourceID: shop.ID, WorkshopName: shop.Name, Number: uint(9 + i), Period: "2026-10", Sheet: sheet("1")}
		check(db.Create(&d).Error)
		docs = append(docs, d)
	}
	price := int64(325)
	input := service.ActInput{Number: "22", Period: "2026-10", Date: "2026-10-31", From: "2026-10-01", To: "2026-10-31", Rate: 10000, Documents: []uint{docs[0].ID, docs[1].ID}, Prices: map[string]*int64{"Цех|Кабель|м|contractor": &price}}
	first, e := service.MakeCompletedAct(db, a.ID, 0, input, true)
	check(e)
	input.Number = "23"
	input.Documents = []uint{docs[2].ID}
	second, e := service.MakeCompletedAct(db, a.ID, 0, input, true)
	check(e)
	transfer, e := service.SaveTransfer(db, a.ID, 0, service.TransferInput{Number: 1, Period: input.Period, Date: input.Date, Acts: []uint{first.ID}}, false)
	check(e)
	check(db.Model(&docs[1]).Update("sheet", sheet("3")).Error)
	changes, e := service.CompletedActChanges(db, a.ID, 0)
	check(e)
	if len(changes) != 1 || len(changes[first.ID]) != 1 || changes[first.ID][0] != "Обновлена ведомость № 11" {
		t.Fatal(changes)
	}
	call := func(id uint) int {
		t.Helper()
		url := "/refresh-all"
		if id != 0 {
			url = "/refresh"
		}
		r := httptest.NewRequest("POST", url, nil)
		r.Pattern = url
		r.SetPathValue("id", strconv.Itoa(int(a.ID)))
		if id != 0 {
			r.SetPathValue("actId", strconv.Itoa(int(id)))
		}
		w := httptest.NewRecorder()
		CompletedWorkActHandler(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var result struct {
			Updated  int
			Failures []string
		}
		check(json.Unmarshal(w.Body.Bytes(), &result))
		if len(result.Failures) > 0 {
			t.Fatal(result.Failures)
		}
		return result.Updated
	}
	if first.Snapshot.Hours != 200 || call(first.ID) != 1 || call(first.ID) != 0 {
		t.Fatal("неверное одиночное обновление")
	}
	check(db.First(&first, first.ID).Error)
	if first.Snapshot.Hours != 400 || first.Snapshot.ContractorMaterials != 1300 || first.Version != 2 {
		t.Fatal(first)
	}
	raw, e := service.CompletedActExcel(first)
	check(e)
	book, e := excelize.OpenReader(bytes.NewReader(raw))
	check(e)
	defer book.Close()
	value, e := book.CalcCellValue(book.GetSheetName(0), "D29", excelize.Options{RawCellValue: true})
	check(e)
	if value != "413" {
		t.Fatal(value)
	}
	next, e := service.ReadTransfer(db, a.ID, transfer.ID)
	check(e)
	if !next.Changed || next.Total != transfer.Total {
		t.Fatal(next)
	}
	check(db.Model(&docs[0]).Update("sheet", sheet("4")).Error)
	check(db.Model(&docs[2]).Update("sheet", sheet("5")).Error)
	if call(0) != 2 || call(0) != 0 {
		t.Fatal("массовое обновление")
	}
	check(db.First(&second, second.ID).Error)
	if second.Snapshot.Hours != 500 {
		t.Fatal(second)
	}
}
