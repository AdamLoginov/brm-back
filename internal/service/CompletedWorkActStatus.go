// новый код chat: сверка акта с сохранёнными ведомостями без чтения файлов Excel.
package service

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"project/internal/models"
	"slices"
)

func statementSourceHash(d models.WorkStatementDocument) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(d.Sheet)))
}

func sectionMatches(saved models.ActSection, d models.WorkStatementDocument) bool {
	if saved.SourceHash != "" {
		return saved.SourceHash == statementSourceHash(d)
	}
	// Старые акты содержат только поля, перенесённые в печатный раздел.
	var current models.ActSection
	if readStatementSection(d, &current) != nil || saved.Hours != current.Hours || !slices.Equal(saved.Works, current.Works) || len(saved.Materials) != len(current.Materials) {
		return false
	}
	if d.WorkshopName != "" && saved.Name != current.Name {
		return false
	}
	for i, m := range current.Materials {
		old := saved.Materials[i]
		if old.Name != m.Name || old.Unit != m.Unit || old.Quantity != m.Quantity || old.IsContractor != m.IsContractor {
			return false
		}
	}
	return true
}

func CompletedActChanges(db *gorm.DB, a, id uint) (map[uint][]string, error) {
	type row struct {
		ActID                        uint
		Section                      string
		models.WorkStatementDocument `gorm:"embedded"`
	}
	query := db.Table("completed_work_acts AS act").Select("act.id AS act_id, section.value AS section, d.id,d.number,d.sheet,d.kind,d.workshop_name,d.position_label,d.block_name").
		Joins("JOIN json_each(act.snapshot,'$.sections') AS section LEFT JOIN work_statement_documents AS d ON d.id=json_extract(section.value,'$.document_id') AND d.agreement_id=act.agreement_id").
		Where("act.agreement_id=?", a).Order("act.id,section.key")
	if id != 0 {
		query = query.Where("act.id=?", id)
	}
	var rows []row
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := map[uint][]string{}
	for _, r := range rows {
		var sec models.ActSection
		if err := json.Unmarshal([]byte(r.Section), &sec); err != nil {
			return nil, err
		}
		if r.ID == 0 {
			result[r.ActID] = append(result[r.ActID], "Удалена ведомость: "+sec.Name)
			continue
		}
		if !sectionMatches(sec, r.WorkStatementDocument) {
			label := sec.Name
			if r.Number > 0 {
				label = fmt.Sprintf("№ %d", r.Number)
			}
			result[r.ActID] = append(result[r.ActID], "Обновлена ведомость "+label)
		}
	}
	return result, nil
}

// Проверяем повторно под блокировкой договора, чтобы повторный запрос не менял версию.
func RefreshCompletedAct(db *gorm.DB, a, id uint) (bool, error) {
	updated := false
	err := WorkTransaction(db, a, func(tx *gorm.DB) error {
		var act models.CompletedWorkAct
		if err := tx.Where("agreement_id=?", a).First(&act, id).Error; err != nil {
			return err
		}
		changes, err := CompletedActChanges(tx, a, id)
		if err != nil || len(changes[id]) == 0 {
			return err
		}
		s := act.Snapshot
		in := ActInput{refresh: true, Version: act.Version, Number: act.Number, Period: act.Period, Construction: s.Construction, Object: s.Object, Date: s.Date, From: s.From, To: s.To, Rate: s.Rate}
		for _, sec := range s.Sections {
			in.Documents = append(in.Documents, sec.DocumentID)
		}
		_, err = MakeCompletedAct(tx, a, id, in, true)
		updated = err == nil
		return err
	})
	return updated, err
}
