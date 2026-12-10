// --------- новый код chat: справочники, изоляция договора и запрет удаления используемых связей
package handlers

import (
	"encoding/json"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"path/filepath"
	"project/internal/database"
	"project/internal/models"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestWorkReferences(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "refs.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	previous := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = previous; sql, _ := db.DB(); sql.Close() })
	if err := db.AutoMigrate(&models.Agreement{}, &models.EmployeeCard{}, &models.MeasurementUnit{}, &models.AgreementWorkshop{}, &models.AgreementWorkBlock{}, &models.AgreementWorkPosition{}, &models.WorkOrderGuest{}, &models.WorkOrderShift{}, &models.WorkOrderTask{}, &models.WarehouseMaterial{}); err != nil {
		t.Fatal(err)
	}
	a, b := models.Agreement{Name: "A"}, models.Agreement{Name: "B"}
	db.Create(&a)
	db.Create(&b)
	call := func(method, kind string, agreement, id uint, body string) int {
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		r.SetPathValue("id", strconv.Itoa(int(agreement)))
		r.SetPathValue("kind", kind)
		r.SetPathValue("referenceId", strconv.Itoa(int(id)))
		w := httptest.NewRecorder()
		WorkOrderReferenceHandler(w, r)
		return w.Code
	}
	if call("POST", "units", a.ID, 0, `{"name":"  Метр "}`) != 200 {
		t.Fatal("unit create")
	}
	if call("POST", "units", b.ID, 0, `{"name":"МЕТР"}`) != 409 {
		t.Fatal("global duplicate")
	}
	if call("POST", "workshops", a.ID, 0, `{"name":"Цех"}`) != 200 {
		t.Fatal("shop create")
	}
	var shop models.AgreementWorkshop
	db.First(&shop)
	if call("PATCH", "workshops", b.ID, shop.ID, `{"name":"Чужой"}`) != 404 {
		t.Fatal("foreign reference changed")
	}
	block := models.AgreementWorkBlock{AgreementID: a.ID, WorkshopID: shop.ID, Name: "Блок", NameKey: "блок"}
	db.Create(&block)
	if call("DELETE", "workshops", a.ID, shop.ID, "") != 400 {
		t.Fatal("used workshop deleted")
	}
	position := models.AgreementWorkPosition{AgreementID: a.ID, BlockID: block.ID, Number: "1013", Name: "Тест"}
	db.Create(&position)
	if call("DELETE", "blocks", a.ID, block.ID, "") != 400 {
		t.Fatal("used block deleted")
	}
	var unit models.MeasurementUnit
	db.First(&unit)
	material := models.WarehouseMaterial{AgreementID: a.ID, WorkshopID: shop.ID, UnitID: unit.ID, Name: "Кабель", NameKey: "кабель"}
	db.Create(&material)
	if call("DELETE", "units", a.ID, unit.ID, "") != 400 {
		t.Fatal("used unit deleted")
	}
	task := models.WorkOrderTask{PositionID: position.ID, UnitID: unit.ID}
	db.Create(&task)
	if call("DELETE", "positions", a.ID, position.ID, "") != 400 {
		t.Fatal("used position deleted")
	}
	if call("PATCH", "units", a.ID, unit.ID, `{"name":"м"}`) != 200 {
		t.Fatal("rename used unit denied")
	}
	if call("GET", "", a.ID, 0, "") != 200 {
		t.Fatal("references load")
	}
	// --------- новый код chat: блок без позиций может быть напрямую указан в работе.
	directBlock := models.AgreementWorkBlock{AgreementID: a.ID, WorkshopID: shop.ID, Name: "Самостоятельный", NameKey: "самостоятельный"}
	db.Create(&directBlock)
	db.Create(&models.WorkOrderTask{BlockID: directBlock.ID})
	if call("DELETE", "blocks", a.ID, directBlock.ID, "") != 400 {
		t.Fatal("directly used block deleted")
	}
	otherShop := models.AgreementWorkshop{AgreementID: a.ID, Name: "Второй цех", NameKey: "второй цех"}
	db.Create(&otherShop)
	if call("PATCH", "blocks", a.ID, directBlock.ID, `{"name":"Самостоятельный","workshop_id":`+strconv.Itoa(int(otherShop.ID))+`}`) != 400 {
		t.Fatal("directly used block moved")
	}
	// --------- конец нового кода chat

	// --------- новый код chat: перенос сохраняет связи работ и обновляет версию смены.
	t.Run("move position with existing work", func(t *testing.T) {
		shift := models.WorkOrderShift{AgreementID: a.ID, WorkshopID: shop.ID, Number: 1, Version: 7}
		if err := db.Create(&shift).Error; err != nil {
			t.Fatal(err)
		}
		tasks := []models.WorkOrderTask{
			{ShiftID: shift.ID, PositionID: position.ID, BlockID: block.ID},
			{ShiftID: shift.ID, PositionID: position.ID}, // старая запись без собственного block_id
			{ShiftID: shift.ID, BlockID: block.ID},
		}
		if err := db.Create(&tasks).Error; err != nil {
			t.Fatal(err)
		}
		move := func(blockID uint, number string) int {
			return call("PATCH", "positions", a.ID, position.ID, `{"name":"Тест","number":"`+number+`","block_id":`+strconv.Itoa(int(blockID))+`}`)
		}
		foreignShopBlock := models.AgreementWorkBlock{AgreementID: a.ID, WorkshopID: otherShop.ID, Name: "Другой цех", NameKey: "другой"}
		if err := db.Create(&foreignShopBlock).Error; err != nil {
			t.Fatal(err)
		}
		if code := move(foreignShopBlock.ID, position.Number); code != 400 {
			t.Fatalf("cross-workshop move: %d", code)
		}
		duplicate := models.AgreementWorkPosition{AgreementID: a.ID, BlockID: directBlock.ID, Number: "20"}
		if err := db.Create(&duplicate).Error; err != nil {
			t.Fatal(err)
		}
		if code := move(directBlock.ID, duplicate.Number); code != 409 {
			t.Fatalf("duplicate position: %d", code)
		}
		if code := move(directBlock.ID, position.Number); code != 200 {
			t.Fatalf("move position: %d", code)
		}
		for i, want := range []uint{directBlock.ID, directBlock.ID, block.ID} {
			var saved models.WorkOrderTask
			if err := db.First(&saved, tasks[i].ID).Error; err != nil || saved.BlockID != want || saved.PositionID != tasks[i].PositionID {
				t.Fatalf("task %d: %+v, %v", i, saved, err)
			}
		}
		if err := db.First(&position, position.ID).Error; err != nil || position.BlockID != directBlock.ID {
			t.Fatalf("position not moved: %+v, %v", position, err)
		}
		if err := db.First(&shift, shift.ID).Error; err != nil || shift.Version != 8 {
			t.Fatalf("shift version: %d, %v", shift.Version, err)
		}
	})
	// --------- конец нового кода chat

	// --------- новый код chat: запись подписантов и выдача из справочника после повторного чтения БД
	t.Run("workshop statement signers", func(t *testing.T) {
		readShop := func(id uint) models.AgreementWorkshop {
			t.Helper()
			r := httptest.NewRequest("GET", "/", nil)
			r.SetPathValue("id", strconv.Itoa(int(a.ID)))
			w := httptest.NewRecorder()
			WorkOrderReferenceHandler(w, r)
			var references struct {
				Workshops []models.AgreementWorkshop `json:"workshops"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &references); w.Code != 200 || err != nil {
				t.Fatalf("cannot read workshops: %d, %v", w.Code, err)
			}
			for _, workshop := range references.Workshops {
				if workshop.ID == id {
					return workshop
				}
			}
			t.Fatalf("missing workshop %d", id)
			return models.AgreementWorkshop{}
		}
		if readShop(shop.ID).StatementSigners != nil {
			t.Fatal("expected no settings for existing workshop")
		}
		const body = `{"name":"Цех с подписями","statement_signers":{"approver":{"position":" Директор ","name":" А.В. Иванов "},"signers":[{"position":" Механик "},{"name":" Б.И. Сидоров "},{}]}}`
		if code := call("POST", "workshops", a.ID, 0, body); code != 200 {
			t.Fatalf("create with signers: %d", code)
		}
		var created models.AgreementWorkshop
		if err := db.Where("agreement_id = ? AND name = ?", a.ID, "Цех с подписями").First(&created).Error; err != nil {
			t.Fatal(err)
		}
		want := &models.WorkshopStatementSigners{
			Approver: models.StatementSigner{Position: "Директор", Name: "А.В. Иванов"},
			Signers:  []models.StatementSigner{{Position: "Механик"}, {Name: "Б.И. Сидоров"}, {}},
		}
		if got := readShop(created.ID).StatementSigners; !reflect.DeepEqual(got, want) {
			t.Fatalf("stored signers: %#v", got)
		}
		if code := call("PATCH", "workshops", a.ID, created.ID, `{"name":"Переименован"}`); code != 200 {
			t.Fatal("rename failed", code)
		}
		if code := call("PATCH", "workshops", b.ID, created.ID, `{"name":"Чужой","statement_signers":{}}`); code != 404 {
			t.Fatal("foreign write allowed", code)
		}
		if code := call("PATCH", "units", a.ID, unit.ID, `{"name":"м","statement_signers":{}}`); code != 400 {
			t.Fatal("accepted workshop signers for a unit", code)
		}
		tooLong := strings.Repeat("Я", 32766) + "𐐀"
		if code := call("PATCH", "workshops", a.ID, created.ID, `{"name":"Переименован","statement_signers":{"signers":[{"name":"`+tooLong+`"}]}}`); code != 400 {
			t.Fatal("oversized Excel cell accepted", code)
		}
		if got := readShop(created.ID); got.Name != "Переименован" || !reflect.DeepEqual(got.StatementSigners, want) {
			t.Fatal("unexpected settings after rename or rejected updates", got)
		}
		if code := call("PATCH", "workshops", a.ID, created.ID, `{"name":"Переименован","statement_signers":{"signers":[{"name":"Новый подписант"}]}}`); code != 200 {
			t.Fatal("updating signers failed", code)
		}
		want = &models.WorkshopStatementSigners{Signers: []models.StatementSigner{{Name: "Новый подписант"}}}
		if got := readShop(created.ID).StatementSigners; !reflect.DeepEqual(got, want) {
			t.Fatal("replacement failed", got)
		}
		if code := call("PATCH", "workshops", a.ID, created.ID, `{"name":"Переименован","statement_signers":{}}`); code != 200 {
			t.Fatal("clearing settings failed", code)
		}
		if got := readShop(created.ID).StatementSigners; got == nil || len(got.Signers) != 0 || got.Approver != (models.StatementSigner{}) {
			t.Fatal("expected empty settings", got)
		}
	})
	// --------- конец нового кода chat
}

// --------- конец нового кода chat
