// новый код chat: акт собирается из сохранённых ведомостей договора.
package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"math"
	"project/internal/models"
	"strconv"
	"strings"
	"time"
)

// новый код chat: сохранённые разделы актов определяют занятость ведомости.
func statementActLinks(db *gorm.DB, agreement uint) (map[uint][]models.StatementActLink, error) {
	var rows []struct {
		DocumentID              uint
		models.StatementActLink `gorm:"embedded"`
	}
	err := db.Raw(`SELECT DISTINCT json_extract(s.value,'$.document_id') AS document_id,
		a.id, a.number, json_extract(a.snapshot,'$.date') AS date
		FROM completed_work_acts a, json_each(a.snapshot,'$.sections') s
		WHERE a.agreement_id=? ORDER BY a.id`, agreement).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	links := make(map[uint][]models.StatementActLink)
	for _, row := range rows {
		links[row.DocumentID] = append(links[row.DocumentID], row.StatementActLink)
	}
	return links, nil
}

func AttachStatementActs(db *gorm.DB, agreement uint, list []models.WorkStatementDocument) error {
	if len(list) == 0 {
		return nil
	}
	links, err := statementActLinks(db, agreement)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Acts = links[list[i].ID]
	}
	return nil
}

type ActInput struct {
	UseWorkshopSigners bool              `json:"use_workshop_signers"` // новый код chat: явная замена подписей при редактировании
	refresh            bool              // новый код chat: включается только обработчиком явного обновления
	SignerWorkshop     string            `json:"signer_workshop"`    // новый код chat
	SignerWorkshopID   uint              `json:"signer_workshop_id"` // новый код chat
	Number             string            `json:"number"`
	Period             string            `json:"period"`
	Construction       string            `json:"construction"`
	Object             string            `json:"object"`
	Date               string            `json:"date"`
	From               string            `json:"from"`
	To                 string            `json:"to"`
	Rate               int64             `json:"rate"`
	Version            uint              `json:"version"`
	Documents          []uint            `json:"documents"`
	Prices             map[string]*int64 `json:"prices"`
}

func actSource(tx *gorm.DB, a, id uint, period string) (models.ActSection, error) {
	var doc models.WorkStatementDocument
	var sec models.ActSection
	if err := tx.Omit("workbook").Where("agreement_id = ?", a).First(&doc, id).Error; err != nil {
		return sec, err
	}
	if doc.Period == "" || doc.WorkshopName == "" {
		if err := statementLabels(tx, &doc); err != nil {
			return sec, err
		}
	}
	if doc.Period != period {
		return sec, errors.New("Ведомость относится к другому месяцу")
	}
	sec.DocumentID = id
	// новый код chat: привязка к цеху по устойчивому ключу справочника.
	sec.WorkshopName = doc.WorkshopName
	switch doc.Kind {
	case "position":
		if err := tx.Model(&models.AgreementWorkPosition{}).Joins("JOIN agreement_work_blocks b ON b.id=agreement_work_positions.block_id").Where("agreement_work_positions.id=? AND b.agreement_id=?", doc.SourceID, a).Select("b.workshop_id").Scan(&sec.WorkshopID).Error; err != nil {
			return sec, err
		}
	case "block":
		if err := tx.Model(&models.AgreementWorkBlock{}).Where("id=? AND agreement_id=?", doc.SourceID, a).Select("workshop_id").Scan(&sec.WorkshopID).Error; err != nil {
			return sec, err
		}
	case "shop":
		sec.WorkshopID = doc.SourceID
	}
	if err := readStatementSection(doc, &sec); err != nil {
		return sec, err
	}
	for i := range sec.Materials {
		m := &sec.Materials[i]
		stock, err := statementMaterial(tx, a, doc.WorkshopName, *m)
		if err != nil {
			return sec, err
		}
		m.Number = stock.NomenclatureNumber
		if stock.UnitPriceKopecks > 0 {
			m.Price = &stock.UnitPriceKopecks
		}
		identity := m.Number
		if identity == "" {
			identity = doc.WorkshopName + "|" + m.Name
		}
		m.Key = identity + "|" + m.Unit
		if m.IsContractor {
			m.Key += "|contractor"
		}
	}
	return sec, nil
}

// новый код chat: общий разбор сохранённых строк для сравнения и расчёта.
func readStatementSection(doc models.WorkStatementDocument, sec *models.ActSection) error {
	sec.SourceHash = statementSourceHash(doc)
	switch doc.Kind {
	case "position":
		sec.Name = "Поз. " + doc.PositionLabel
	case "block":
		sec.Name = doc.BlockName + " · Без позиции"
	case "shop":
		sec.Name = doc.WorkshopName + " · Без блока и позиции"
	}
	var rows [][]string
	if err := json.Unmarshal([]byte(doc.Sheet), &rows); err != nil {
		return err
	}
	for i := 13; i < len(rows); i++ {
		row := rows[i]
		if len(row) < 4 || row[0] == "" {
			break
		}
		if !strings.Contains(row[0], ".") {
			if len(row) < 5 {
				return errors.New("В ведомости отсутствует графа часов")
			}
			var h float64
			parts := strings.Fields(statementHours(row))
			if len(parts) > 0 && parts[0] != "—" && parts[0] != "-" {
				var err error
				h, err = strconv.ParseFloat(strings.ReplaceAll(parts[0], ",", "."), 64)
				if err != nil {
					return fmt.Errorf("Часы работы «%s»: %w", row[1], err)
				}
			}
			sec.Hours += int64(math.Round(h * 100))
			sec.Works = append(sec.Works, row[1])
			continue
		}
		// новый код chat: принадлежность берём из сохранённой ведомости.
		contractor := len(row) > 5 && row[5] == (models.WarehouseMaterial{IsContractor: true}).OwnerNote()
		q, err := strconv.ParseFloat(strings.ReplaceAll(row[3], ",", "."), 64)
		if err != nil {
			return err
		}
		m := models.ActMaterial{IsContractor: contractor, Name: row[1], Unit: row[2], Quantity: int64(math.Round(q * 1000))}
		sec.Materials = append(sec.Materials, m)
	}
	return nil
}

func statementMaterial(tx *gorm.DB, a uint, shop string, m models.ActMaterial) (models.WarehouseMaterial, error) {
	var stock models.WarehouseMaterial
	err := tx.Model(&stock).Joins("JOIN agreement_workshops s ON s.id=warehouse_materials.workshop_id JOIN measurement_units u ON u.id=warehouse_materials.unit_id").Where("warehouse_materials.agreement_id=? AND s.name=? AND warehouse_materials.name=? AND u.name=? AND warehouse_materials.is_contractor = ?", a, shop, m.Name, m.Unit, m.IsContractor).Limit(1).Find(&stock).Error
	return stock, err
}

// Стоимости хранятся в копейках, каждая строка округляется до копейки.
func actAmount(quantity, price, scale int64) (int64, error) {
	if quantity < 0 || price < 0 || (price > 0 && quantity > (math.MaxInt64-scale/2)/price) {
		return 0, errors.New("Сумма вне допустимого диапазона")
	}
	return (quantity*price + scale/2) / scale, nil
}

// новый код chat: для прежних снимков получаем дату договора при чтении.
func ResolveActContractDate(db *gorm.DB, act *models.CompletedWorkAct) error {
	if act.Snapshot.ContractDate != nil {
		return nil
	}
	var agreement models.Agreement
	if err := db.Select("contract_date").Where("id = ?", act.AgreementID).Find(&agreement).Error; err != nil {
		return err
	}
	act.Snapshot.ContractDate = &agreement.ContractDate
	return nil
}

func MakeCompletedAct(db *gorm.DB, a, id uint, in ActInput, save bool) (models.CompletedWorkAct, error) {
	var act models.CompletedWorkAct
	build := func(tx *gorm.DB) error {
		if _, err := time.Parse("2006-01", in.Period); err != nil {
			return errors.New("Выберите месяц")
		}
		if in.Rate < 0 {
			return errors.New("Цена часа должна быть неотрицательной")
		}
		if save {
			if strings.TrimSpace(in.Number) == "" || len(in.Documents) == 0 {
				return errors.New("Укажите номер акта и выберите ведомости")
			}
			for _, d := range []string{in.Date, in.From, in.To} {
				if _, err := time.Parse("2006-01-02", d); err != nil {
					return errors.New("Проверьте даты акта")
				}
			}
			if in.From > in.To {
				return errors.New("Начало периода позже окончания")
			}
		}
		s := models.ActSnapshot{Construction: in.Construction, Object: in.Object, Date: in.Date, From: in.From, To: in.To, Rate: in.Rate}
		old := map[uint]models.ActSection{}
		if id != 0 {
			if err := tx.Where("agreement_id=?", a).First(&act, id).Error; err != nil {
				return err
			}
			if save && act.Version != in.Version {
				return errors.New("Акт изменился. Откройте его заново")
			}
			s.Contract, s.Customer, s.Signatures = act.Snapshot.Contract, act.Snapshot.Customer, act.Snapshot.Signatures
			if err := ResolveActContractDate(tx, &act); err != nil { // новый код chat
				return err
			}
			s.ContractDate = act.Snapshot.ContractDate
			if in.Period == act.Period {
				for _, sec := range act.Snapshot.Sections {
					old[sec.DocumentID] = sec
				}
			}
		} else {
			var agreement models.Agreement
			if err := tx.First(&agreement, a).Error; err != nil {
				return err
			}
			s.Contract, s.Customer = agreement.Number, agreement.Customer
			s.ContractDate = &agreement.ContractDate // новый код chat: сохраняем в том числе пустую дату
		}
		seen := map[uint]bool{}
		links, err := statementActLinks(tx, a)
		if err != nil {
			return err
		}
		indexes := map[string]int{}
		for i, docID := range in.Documents {
			if seen[docID] {
				return errors.New("Ведомость выбрана дважды")
			}
			seen[docID] = true
			sec, ok := old[docID]
			var err error
			if !ok || in.refresh {
				if owners := links[docID]; !ok && len(owners) > 0 {
					owner := owners[0]
					date, err := time.Parse("2006-01-02", owner.Date)
					display := owner.Date
					if err == nil {
						display = date.Format("02.01.2006")
					}
					return fmt.Errorf("Ведомость уже включена в акт № %s от %s", owner.Number, display)
				}
				sec, err = actSource(tx, a, docID, in.Period)
				if err != nil {
					return err
				}
			}
			sec.Amount, err = actAmount(sec.Hours, s.Rate, 100)
			if err != nil {
				return err
			}
			if sec.Hours > math.MaxInt64-s.Hours {
				return errors.New("Сумма акта слишком велика")
			}
			s.Hours += sec.Hours
			s.Sections = append(s.Sections, sec)
			for _, m := range sec.Materials {
				idx, ok := indexes[m.Key]
				if !ok {
					idx = len(s.Materials)
					indexes[m.Key] = idx
					copy := m
					copy.Quantity = 0
					s.Materials = append(s.Materials, copy)
				}
				item := &s.Materials[idx]
				item.Quantity += m.Quantity
				item.Points = append(item.Points, fmt.Sprintf("п. %d — %s %s", i+1, strings.TrimRight(strings.TrimRight(workDecimal(m.Quantity, 3), "0"), "."), m.Unit))
			}
		}
		oldPrices := map[string]*int64{}
		for _, m := range act.Snapshot.Materials {
			oldPrices[m.Key] = m.Price
		}
		for i := range s.Materials {
			m := &s.Materials[i]
			if p, ok := oldPrices[m.Key]; ok {
				m.Price = p
			}
			if p, ok := in.Prices[m.Key]; ok {
				m.Price = p
			}
			if m.Price != nil {
				amount, err := actAmount(m.Quantity, *m.Price, 1000)
				if err != nil {
					return err
				}
				m.Amount = amount
				if amount > math.MaxInt64-s.MaterialTotal {
					return errors.New("Стоимость материалов слишком велика")
				}
				s.MaterialTotal += amount
				if m.IsContractor {
					s.ContractorMaterials += amount
				}
			}
		}
		if err := CalculateCompletedActLabor(&s); err != nil {
			return err
		} // новый код chat
		// новый код chat: подписи прежних актов сохраняем при обычном редактировании.
		if err := applyActSigners(tx, a, act, in, &s); err != nil { // новый код chat
			return err
		}
		act.AgreementID, act.Number, act.Period, act.Snapshot = a, strings.TrimSpace(in.Number), in.Period, s
		if save {
			act.Version++
			return tx.Save(&act).Error
		}
		return nil
	}
	var err error
	if save {
		err = WorkTransaction(db, a, build)
	} else {
		err = db.Transaction(build)
	}
	return act, err
}

// новый код chat: ФОТ округляется один раз после умножения всех часов акта на ставку.
func CalculateCompletedActLabor(s *models.ActSnapshot) error {
	labor, err := actAmount(s.Hours, s.Rate, 100)
	if err != nil {
		return err
	}
	if s.MaterialTotal > math.MaxInt64-labor {
		return errors.New("Сумма акта слишком велика")
	}
	s.Labor = labor
	s.Total = s.MaterialTotal + labor
	return nil
}

// новый код chat: настройки выбираются в пределах договора, сохранённый состав сохраняется при редактировании.
func applyActSigners(tx *gorm.DB, agreement uint, act models.CompletedWorkAct, in ActInput, s *models.ActSnapshot) error {
	old := act.Snapshot
	s.SignerWorkshopID, s.SignerWorkshop = old.SignerWorkshopID, old.SignerWorkshop
	// новый код chat: сохраняем исторические подписи только когда они действительно есть.
	hasLegacyPeople := len(old.Signatures.Passed)+len(old.Signatures.Accepted) > 0
	if in.refresh || len(s.Sections) == 0 || (hasLegacyPeople && !in.UseWorkshopSigners && act.ID != 0 && old.SignerWorkshop == "" && old.SignerWorkshopID == 0 && in.SignerWorkshop == "" && in.SignerWorkshopID == 0) {
		return nil
	}
	var workshops []models.AgreementWorkshop
	if err := tx.Where("agreement_id=?", agreement).Find(&workshops).Error; err != nil {
		return err
	}
	byID := map[uint]models.AgreementWorkshop{}
	byName := map[string]uint{}
	for _, shop := range workshops {
		byID[shop.ID] = shop
		byName[shop.Name] = shop.ID
	}
	allowed := map[uint]bool{}
	selected := in.SignerWorkshopID
	oldID := old.SignerWorkshopID
	for _, sec := range old.Sections {
		if oldID == 0 && sec.WorkshopName == old.SignerWorkshop {
			oldID = sec.WorkshopID
		}
	}
	for _, sec := range s.Sections {
		id := sec.WorkshopID
		if id == 0 {
			id = byName[sec.WorkshopName]
		}
		if _, ok := byID[id]; !ok {
			return errors.New("Цех ведомости отсутствует в договоре")
		}
		allowed[id] = true
		if selected == 0 && in.SignerWorkshop != "" && sec.WorkshopName == in.SignerWorkshop {
			selected = id
		}
	}
	if selected == 0 && in.SignerWorkshop != "" {
		selected = byName[in.SignerWorkshop]
	}
	if len(allowed) == 1 && in.SignerWorkshopID == 0 && in.SignerWorkshop == "" {
		for id := range allowed {
			selected = id
		}
	}
	if !allowed[selected] {
		return errors.New("Выберите цех для подписантов из выбранных ведомостей")
	}
	shop := byID[selected]
	s.SignerWorkshopID, s.SignerWorkshop = shop.ID, shop.Name
	if !in.UseWorkshopSigners && act.ID != 0 && (oldID == selected || oldID == 0 && old.SignerWorkshop == shop.Name) {
		return nil
	}
	s.Signatures = models.ActSignatures{}
	if shop.ActSigners != nil {
		s.Signatures = *shop.ActSigners
	}
	return nil
}
