// новый код chat: привязки и снимок изменяются в одной транзакции договора.
package service

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"math"
	"project/internal/models"
	"time"
)

type TransferInput struct {
	models.TransferFields
	Number  uint32 `json:"number"`
	Date    string `json:"date"`
	Period  string `json:"period"`
	Version uint   `json:"version"`
	Acts    []uint `json:"acts"`
}

func ReadTransfer(tx *gorm.DB, a, id uint) (models.TransferAct, error) {
	var d models.TransferAct
	if err := tx.Where("agreement_id=?", a).First(&d, id).Error; err != nil {
		return d, err
	}
	var versions []struct{ ID, Version uint }
	if err := tx.Model(&models.CompletedWorkAct{}).Select("id,version").Where("agreement_id=? AND id IN (SELECT completed_work_act_id FROM transfer_act_links WHERE transfer_act_id=?)", a, id).Find(&versions).Error; err != nil {
		return d, err
	}
	current := map[uint]uint{}
	for _, v := range versions {
		current[v.ID] = v.Version
	}
	for _, s := range d.Sources {
		if current[s.ID] != s.Version {
			d.Changed = true
			break
		}
	}
	err := CalculateTransferWork(&d) // новый код chat: используем часы и ставки сохранённого снимка
	return d, err
}

// новый код chat: каждая строка работ округляется до копеек после объединения часов по ставке.
func CalculateTransferWork(d *models.TransferAct) error {
	d.WorkRows = nil
	d.Hours, d.Labor = 0, 0
	indices := map[int64]int{}
	for _, s := range d.Sources {
		if s.Hours < 0 || s.Hours > math.MaxInt64-d.Hours {
			return errors.New("Недопустимое количество часов")
		}
		i, ok := indices[s.Rate]
		if !ok {
			i = len(d.WorkRows)
			indices[s.Rate] = i
			d.WorkRows = append(d.WorkRows, models.TransferSource{Rate: s.Rate})
		}
		d.WorkRows[i].Hours += s.Hours
		d.Hours += s.Hours
	}
	for i := range d.WorkRows {
		row := &d.WorkRows[i]
		amount, err := actAmount(row.Hours, row.Rate, 100)
		if err != nil {
			return err
		}
		if amount > math.MaxInt64-d.Labor {
			return errors.New("Сумма акта слишком велика")
		}
		row.Labor = amount
		d.Labor += amount
	}
	if d.Materials < 0 || d.Materials > math.MaxInt64-d.Labor {
		return errors.New("Сумма акта слишком велика")
	}
	d.Total = d.Labor + d.Materials
	d.VAT = d.Total/122*22 + (d.Total%122*22+61)/122
	d.Words = transferMoneyWords(d.Total)
	return nil
}
func TransferSigners(db *gorm.DB, a uint) (models.TransferSignerSettings, error) {
	var settings models.TransferSignerSettings
	err := db.Where("agreement_id=?", a).Limit(1).Find(&settings).Error
	return settings, err
}

func SaveTransfer(db *gorm.DB, a, id uint, in TransferInput, refresh bool) (models.TransferAct, error) {
	var d models.TransferAct
	err := WorkTransaction(db, a, func(tx *gorm.DB) error {
		old := map[uint]models.TransferSource{}
		if id != 0 {
			if err := tx.Where("agreement_id=?", a).First(&d, id).Error; err != nil {
				return err
			}
			if in.Version != d.Version {
				return errors.New("Акт изменился. Откройте его заново")
			}
			for _, s := range d.Sources {
				old[s.ID] = s
			}
			if refresh {
				in.Number, in.Period, in.Date, in.TransferFields = d.Number, d.Period, d.Date, d.TransferFields
				in.Acts = nil
				for _, s := range d.Sources {
					in.Acts = append(in.Acts, s.ID)
				}
			}
		}
		// новый код chat: фиксируем подписи только при создании документа.
		if id == 0 {
			settings, err := TransferSigners(tx, a)
			if err != nil {
				return err
			}
			in.ContractorSigner, in.CustomerSigner = settings.ContractorSigner, settings.CustomerSigner
		} else {
			in.ContractorSigner, in.CustomerSigner = d.ContractorSigner, d.CustomerSigner
		}
		if in.Number == 0 || len(in.Acts) == 0 {
			return errors.New("Укажите номер и выберите акты выполненных работ")
		}
		if _, err := time.Parse("2006-01", in.Period); err != nil {
			return errors.New("Укажите месяц акта")
		}
		if _, err := time.Parse("2006-01-02", in.Date); err != nil {
			return errors.New("Укажите дату акта")
		}
		if in.Materials < 0 {
			return errors.New("Стоимость материалов должна быть положительной или нулевой")
		}
		var duplicate int64
		if err := tx.Model(&models.TransferAct{}).Where("agreement_id=? AND number=? AND id<>?", a, in.Number, id).Count(&duplicate).Error; err != nil {
			return err
		}
		if duplicate > 0 {
			return errors.New("Этот номер акта передачи уже занят в договоре")
		}
		d.Number, d.Date, d.Period, d.TransferFields = in.Number, in.Date, in.Period, in.TransferFields
		d.AgreementID = a
		d.Sources = nil
		d.Materials = 0 // новый код chat: сумма из снимков прикреплённых актов
		seen := map[uint]bool{}
		for _, sourceID := range in.Acts {
			if seen[sourceID] {
				return errors.New("Акт выбран дважды")
			}
			seen[sourceID] = true
			var owner models.TransferAct
			result := tx.Model(&models.TransferAct{}).Select("transfer_acts.id,transfer_acts.number").Joins("JOIN transfer_act_links l ON l.transfer_act_id=transfer_acts.id").Where("l.completed_work_act_id=? AND transfer_acts.id<>? AND agreement_id=?", sourceID, id, a).Limit(1).Find(&owner)
			if result.Error != nil {
				return result.Error
			}
			if owner.ID != 0 {
				return fmt.Errorf("Акт уже включён в акт передачи № %d", owner.Number)
			}
			s, ok := old[sourceID]
			if !ok || refresh {
				var src models.CompletedWorkAct
				if err := tx.Where("agreement_id=?", a).First(&src, sourceID).Error; err != nil {
					return err
				}
				s = models.TransferSource{ID: src.ID, Version: src.Version, Number: src.Number, Rate: src.Snapshot.Rate, Hours: src.Snapshot.Hours, Labor: src.Snapshot.Labor, ContractorMaterials: src.Snapshot.ContractorMaterials}
			}
			if s.ContractorMaterials > math.MaxInt64-d.Materials {
				return errors.New("Сумма акта слишком велика")
			}
			d.Materials += s.ContractorMaterials
			d.Sources = append(d.Sources, s)
		}
		if err := CalculateTransferWork(&d); err != nil {
			return err
		}
		d.Count = len(d.Sources)
		d.Version++
		if err := tx.Save(&d).Error; err != nil {
			return err
		}
		if err := tx.Where("transfer_act_id=?", d.ID).Delete(&models.TransferActLink{}).Error; err != nil {
			return err
		}
		links := make([]models.TransferActLink, 0, len(d.Sources))
		for _, s := range d.Sources {
			links = append(links, models.TransferActLink{CompletedWorkActID: s.ID, TransferActID: d.ID})
		}
		return tx.Create(&links).Error
	})
	return d, err
}
func DeleteTransfer(db *gorm.DB, a, id uint) error {
	return WorkTransaction(db, a, func(tx *gorm.DB) error {
		res := tx.Where("agreement_id=? AND id=?", a, id).Delete(&models.TransferAct{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Where("transfer_act_id=?", id).Delete(&models.TransferActLink{}).Error
	})
}
