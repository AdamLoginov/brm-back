// новый код chat: сверяем снимок ведомости, суммы и формулы итогового файла.
package service

import (
	"bytes"
	"github.com/xuri/excelize/v2"
	"project/internal/models"
	"strings"
	"testing"
)

// новый код chat: сверяем обе суммы в Excel с примером цеха 2.
func TestCompletedActExcelOwners(t *testing.T) {
	customer, contractor := int64(8818037), int64(34951383)
	act := models.CompletedWorkAct{Period: "2026-10", Snapshot: models.ActSnapshot{
		Rate: 263241, Sections: []models.ActSection{{Hours: 194600}},
		Materials: []models.ActMaterial{
			{IsContractor: true, Quantity: 1000, Price: &contractor},
			{Quantity: 1000, Price: &customer},
		},
	}}
	raw, err := CompletedActExcel(act)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	for cell, want := range map[string]string{"D29": "5560364.06", "K51": "5472183.69"} {
		got, err := book.CalcCellValue(book.GetSheetName(0), cell, excelize.Options{RawCellValue: true})
		if err != nil || got != want {
			t.Fatalf("%s: %s (%v), ожидается %s", cell, got, err, want)
		}
	}
}

// новый код chat: проверяем отображаемый результат формулы после чтения скачанного файла.
func TestCompletedActExcelFractionalHours(t *testing.T) {
	// новый код chat: при сложении отдельно округлённых строк сумма была бы на копейку больше.
	act := models.CompletedWorkAct{Period: "2026-10", Snapshot: models.ActSnapshot{Hours: 50650, Rate: 10002, Sections: []models.ActSection{{Hours: 50025}, {Hours: 625}}}}
	raw, err := CompletedActExcel(act)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	got, err := book.CalcCellValue(book.GetSheetName(0), "D32")
	if err != nil || got != "506.5" {
		t.Fatalf("D32=%q, ожидалось 506.5: %v", got, err)
	}
	if err := CalculateCompletedActLabor(&act.Snapshot); err != nil || act.Snapshot.Labor != 5066013 {
		t.Fatal(act.Snapshot.Labor, err)
	}
	amount, err := book.CalcCellValue(book.GetSheetName(0), "D31", excelize.Options{RawCellValue: true})
	if err != nil || amount != "50660.13" {
		t.Fatal(amount, err)
	}
}

func TestCompletedWorkAct(t *testing.T) {
	f := newWorkFixture(t)
	if err := f.db.AutoMigrate(&models.ActSignerSettings{}, &models.CompletedWorkAct{}, &models.WorkStatementDocument{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SaveWorkShift(f.db, f.a.ID, 0, f.input()); err != nil {
		t.Fatal(err)
	}
	doc := models.WorkStatementDocument{AgreementID: f.a.ID, BookID: f.book.ID, SourceID: f.position.ID, Kind: "position"}
	if err := SaveStatementDocument(f.db, &doc, false); err != nil {
		t.Fatal(err)
	}
	in := ActInput{Number: "24", Period: "2028-02", From: "2028-02-01", To: "2028-02-29", Date: "2028-02-29", Rate: 263241, Documents: []uint{doc.ID}}
	// новый код chat: один цех выбирается автоматически, смешанный акт требует выбора.
	f.shop.ActSigners = &models.ActSignatures{Passed: []models.StatementSigner{{Name: "Мастер первого цеха", Position: "Мастер"}}}
	if err := f.db.Save(&f.shop).Error; err != nil {
		t.Fatal(err)
	}
	otherDoc := doc
	otherDoc.ID = 0
	otherDoc.Kind, otherDoc.SourceID, otherDoc.WorkshopName = "shop", f.other.ID, f.other.Name
	if err := f.db.Create(&otherDoc).Error; err != nil {
		t.Fatal(err)
	}
	mixed := in
	mixed.Documents = []uint{doc.ID, otherDoc.ID}
	if _, err := MakeCompletedAct(f.db, f.a.ID, 0, mixed, false); err == nil {
		t.Fatal("не запрошен цех")
	}
	mixed.SignerWorkshop = f.other.Name
	empty, err := MakeCompletedAct(f.db, f.a.ID, 0, mixed, false)
	if err != nil || empty.Snapshot.SignerWorkshop != f.other.Name || len(empty.Snapshot.Signatures.Passed) != 0 {
		t.Fatal(empty, err)
	}
	// новый код chat: смешанный акт получает именно выбранный состав, даже после переименования цеха.
	secondSigners := models.ActSignatures{Accepted: []models.StatementSigner{{Name: "Механик второго цеха", Position: "Механик"}}}
	if err := f.db.Model(&f.other).Updates(models.AgreementWorkshop{Name: "Переименованный цех", ActSigners: &secondSigners}).Error; err != nil {
		t.Fatal(err)
	}
	mixed.SignerWorkshop, mixed.SignerWorkshopID = "", f.other.ID
	secondPreview, err := MakeCompletedAct(f.db, f.a.ID, 0, mixed, false)
	if err != nil || secondPreview.Snapshot.SignerWorkshopID != f.other.ID || len(secondPreview.Snapshot.Signatures.Accepted) != 1 || secondPreview.Snapshot.Signatures.Accepted[0].Name != "Механик второго цеха" {
		t.Fatal(secondPreview, err)
	}
	mixed.SignerWorkshopID = f.other.ID + f.shop.ID + 100
	// новый код chat: старый пустой снимок двух цехов требует выбора, одного — заполняется автоматически.
	historical := secondPreview
	historical.ID = 123
	historical.Snapshot.SignerWorkshopID, historical.Snapshot.SignerWorkshop = 0, ""
	historical.Snapshot.Signatures = models.ActSignatures{}
	snap := historical.Snapshot
	if err := applyActSigners(f.db, f.a.ID, historical, ActInput{}, &snap); err == nil {
		t.Fatal("смешанный акт остался без выбора цеха")
	}
	if err := applyActSigners(f.db, f.a.ID, historical, ActInput{SignerWorkshopID: f.other.ID}, &snap); err != nil || len(snap.Signatures.Accepted) != 1 {
		t.Fatal("подписи выбранного цеха", err)
	}
	snap.Sections = snap.Sections[:1]
	if err := applyActSigners(f.db, f.a.ID, historical, ActInput{}, &snap); err != nil || len(snap.Signatures.Passed) != 1 {
		t.Fatal("подписи единственного цеха", err)
	}
	historical.Snapshot.SignerWorkshopID = f.shop.ID
	if err := applyActSigners(f.db, f.a.ID, historical, ActInput{UseWorkshopSigners: true}, &snap); err != nil || len(snap.Signatures.Passed) != 1 {
		t.Fatal("явное заполнение", err)
	}
	if _, err := MakeCompletedAct(f.db, f.a.ID, 0, mixed, false); err == nil {
		t.Fatal("принят посторонний цех")
	}
	// новый код chat: пустая дата фиксируется, старые снимки получают дату договора.
	if empty.Snapshot.ContractDate == nil || *empty.Snapshot.ContractDate != "" {
		t.Fatal("Пустая дата договора не сохранена")
	}
	if err := f.db.Model(&f.a).Update("contract_date", "2026-06-22").Error; err != nil {
		t.Fatal(err)
	}
	previous := empty
	previous.Snapshot.ContractDate = nil
	if err := ResolveActContractDate(f.db, &previous); err != nil || *previous.Snapshot.ContractDate != "2026-06-22" {
		t.Fatal("Дата старого акта", err)
	}
	act, err := MakeCompletedAct(f.db, f.a.ID, 0, in, true)
	if err != nil {
		t.Fatal(err)
	}
	if act.Snapshot.Hours != 1200 || len(act.Snapshot.Materials) != 1 || act.Snapshot.Materials[0].Quantity != 80125 {
		t.Fatal(act.Snapshot)
	}
	if act.Snapshot.SignerWorkshop != f.shop.Name || len(act.Snapshot.Signatures.Passed) != 1 {
		t.Fatal(act.Snapshot.Signatures)
	}
	// новый код chat: старые дубли видны, новые запрещены, снятие связи освобождает ведомость.
	if _, err := MakeCompletedAct(f.db, f.a.ID, 0, in, true); err == nil || !strings.Contains(err.Error(), "№ 24 от 29.02.2028") {
		t.Fatal("неверная проверка занятой ведомости", err)
	}
	legacy := act
	legacy.ID = 0
	legacy.Number = "25"
	if err := f.db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	list := []models.WorkStatementDocument{doc}
	if err := AttachStatementActs(f.db, f.a.ID, list); err != nil || len(list[0].Acts) != 2 || list[0].Acts[1].ID != legacy.ID {
		t.Fatal(list[0].Acts, err)
	}
	in.Version = act.Version
	if err := f.db.Model(&f.shop).Select("ActSigners").Updates(models.AgreementWorkshop{ActSigners: &secondSigners}).Error; err != nil {
		t.Fatal(err)
	} // новый код chat
	if err := f.db.Model(&f.a).Update("contract_date", "").Error; err != nil {
		t.Fatal(err)
	} // новый код chat
	act, err = MakeCompletedAct(f.db, f.a.ID, act.ID, in, true)
	if err != nil {
		t.Fatal("редактирование исторического акта", err)
	}
	if err := f.db.Delete(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if len(act.Snapshot.Signatures.Passed) != 1 || act.Snapshot.Signatures.Passed[0].Name != "Мастер первого цеха" {
		t.Fatal("сохранённые подписи изменились")
	} // новый код chat
	// новый код chat: Excel и снимок используют одну дату после редактирования договора.
	for _, sample := range []models.CompletedWorkAct{act, empty} {
		raw, err := CompletedActExcel(sample)
		if err != nil {
			t.Fatal(err)
		}
		book, err := excelize.OpenReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		value, err := book.GetCellValue(book.GetSheetName(0), "O18")
		book.Close()
		expected := ""
		if sample.ID == act.ID {
			expected = "22.06.2026"
		}
		if err != nil || value != expected {
			t.Fatalf("O18=%q, ожидалось %q: %v", value, expected, err)
		}
	}
	second := doc
	second.ID = 0
	second.Kind = "shop"
	second.SourceID = f.shop.ID
	if err := f.db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	move := in
	move.Version = act.Version
	move.Documents = []uint{second.ID}
	act, err = MakeCompletedAct(f.db, f.a.ID, act.ID, move, true)
	if err != nil {
		t.Fatal(err)
	}
	reused, err := MakeCompletedAct(f.db, f.a.ID, 0, in, true)
	if err != nil {
		t.Fatal("ведомость не освободилась после редактирования", err)
	}
	if err := f.db.Delete(&reused).Error; err != nil {
		t.Fatal(err)
	}
	in.Version = act.Version
	act, err = MakeCompletedAct(f.db, f.a.ID, act.ID, in, true)
	if err != nil {
		t.Fatal("ведомость не освободилась после удаления акта", err)
	}
	price := int64(10000)
	in.Prices = map[string]*int64{act.Snapshot.Materials[0].Key: &price}
	in.Version = act.Version
	if err = f.db.Delete(&doc).Error; err != nil {
		t.Fatal(err)
	}
	act, err = MakeCompletedAct(f.db, f.a.ID, act.ID, in, true)
	if err != nil {
		t.Fatal(err)
	}
	if act.Snapshot.Labor != 3158892 || act.Snapshot.MaterialTotal != 801250 {
		t.Fatal(act.Snapshot)
	}
	raw, err := CompletedActExcel(act)
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	value, err := book.CalcCellValue(book.GetSheetName(0), "D29", excelize.Options{RawCellValue: true})
	if err != nil || value != "39601.42" {
		t.Fatal(value, err)
	}
}
