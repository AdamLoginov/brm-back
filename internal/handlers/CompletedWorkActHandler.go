// новый код chat: операции с актами в пределах авторизованного договора
package handlers

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"net/http"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"project/internal/service"
	"strconv"
	"strings"
)

// новый код chat: реквизиты передачи для списка и страницы исходного акта.
type TransferReference struct {
	TransferID     uint   `json:"transfer_id"`
	TransferNumber uint32 `json:"transfer_number"`
	TransferDate   string `json:"transfer_date"`
}

func CompletedWorkActHandler(w http.ResponseWriter, r *http.Request) {
	a := workAgreement(w, r)
	if a == 0 {
		return
	}
	db := database.ForRequest(r)
	id := workID(r, "actId")
	if r.PathValue("actId") != "" && id == 0 {
		http.Error(w, "Некорректный акт", 400)
		return
	}
	var err error
	switch {
	case strings.HasSuffix(r.Pattern, "/refresh-all") || strings.HasSuffix(r.Pattern, "/refresh"):
		// новый код chat: ошибка одного документа не откатывает уже обновлённые акты.
		changes, e := service.CompletedActChanges(db, a, id)
		if e != nil {
			workError(w, e)
			return
		}
		var acts []models.CompletedWorkAct
		q := db.Select("id,number").Where("agreement_id=?", a).Order("id")
		if id != 0 {
			q = q.Where("id=?", id)
		}
		if e = q.Find(&acts).Error; e != nil {
			workError(w, e)
			return
		}
		if id != 0 && len(acts) == 0 {
			http.NotFound(w, r)
			return
		}
		updated := 0
		failures := []string{}
		for _, act := range acts {
			if len(changes[act.ID]) == 0 {
				continue
			}
			done, e := service.RefreshCompletedAct(db, a, act.ID)
			if e != nil {
				failures = append(failures, fmt.Sprintf("Акт № %s: %s", act.Number, e))
				continue
			}
			if done {
				updated++
			}
		}
		if updated == 0 {
			middleware.SkipActivityLog(w)
		}
		workJSON(w, map[string]any{"updated": updated, "failures": failures})
		return
	case strings.HasSuffix(r.Pattern, "/signers"):
		// новый код chat: доступ к настройкам только выбранного цеха договора.
		shopID, parseErr := strconv.ParseUint(r.URL.Query().Get("workshop_id"), 10, 64)
		if parseErr != nil || shopID == 0 {
			http.Error(w, "Выберите цех", 400)
			return
		}
		var signatures models.ActSignatures
		if r.Method == "GET" {
			var shop models.AgreementWorkshop
			err = db.Where("agreement_id=? AND id=?", a, shopID).First(&shop).Error
			if err == nil && shop.ActSigners != nil {
				signatures = *shop.ActSigners
			}
		} else {
			if !workDecode(w, r, &signatures) {
				return
			}
			for _, group := range [][]models.StatementSigner{signatures.Passed, signatures.Accepted} {
				for _, p := range group {
					if strings.TrimSpace(p.Position) == "" || strings.TrimSpace(p.Name) == "" {
						http.Error(w, "Укажите должность и ФИО подписанта", 400)
						return
					}
				}
			}
			err = service.WorkTransaction(db, a, func(tx *gorm.DB) error {
				var shop models.AgreementWorkshop
				if err := tx.Where("agreement_id=? AND id=?", a, shopID).First(&shop).Error; err != nil {
					return err
				}
				shop.ActSigners = &signatures
				return tx.Model(&shop).Select("ActSigners").Updates(&shop).Error
			})
		}
		if err == nil {
			workJSON(w, signatures)
			return
		}
	case r.Method == "POST" || r.Method == "PUT":
		var in service.ActInput
		if !workDecode(w, r, &in) {
			return
		}
		var act models.CompletedWorkAct
		act, err = service.MakeCompletedAct(db, a, id, in, !strings.HasSuffix(r.Pattern, "/preview"))
		if err == nil {
			act.Snapshot.Customer = service.CompletedActCustomer // новый код chat: печатная форма редактора
			workJSON(w, act)
			return
		}
	case r.Method == "DELETE":
		err = service.WorkTransaction(db, a, func(tx *gorm.DB) error {
			var count int64
			if e := tx.Model(&models.TransferActLink{}).Where("completed_work_act_id=?", id).Count(&count).Error; e != nil {
				return e
			}
			if count > 0 {
				return errors.New("Сначала удалите привязку в акте приёма-передачи")
			}
			res := tx.Where("agreement_id = ?", a).Delete(&models.CompletedWorkAct{}, id)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			return nil
		})
		if err == nil {
			w.WriteHeader(204)
			return
		}
	case id == 0:
		// новый код chat: для таблицы выбираем из сохранённого снимка только реквизиты и итоги.
		list := []struct {
			Changes             []string `gorm:"-" json:"changes,omitempty"` // новый код chat
			TransferReference   `gorm:"embedded"`
			ID                  uint   `json:"id"`
			Number              string `json:"number"`
			Period              string `json:"period"`
			Version             uint   `json:"version"`
			Object              string `json:"object"`
			Construction        string `json:"construction"`
			Date                string `json:"date"`
			Documents           int    `json:"documents"`
			Hours               int64  `json:"hours"`
			Rate                int64  `json:"rate"`                 // новый код chat: для предварительного расчёта передачи
			ContractorMaterials int64  `json:"contractor_materials"` // новый код chat
			Labor               int64  `json:"labor"`
		}{}
		err = db.Model(&models.CompletedWorkAct{}).Select(`completed_work_acts.id, completed_work_acts.number, completed_work_acts.period, completed_work_acts.version,
			coalesce(t.id,0) AS transfer_id, coalesce(t.number,0) AS transfer_number, coalesce(t.date,'') AS transfer_date,
			json_extract(snapshot,'$.object') AS object, json_extract(snapshot,'$.construction') AS construction,
			json_extract(snapshot,'$.date') AS date, json_array_length(snapshot,'$.sections') AS documents,
			json_extract(snapshot,'$.hours') AS hours, json_extract(snapshot,'$.rate') AS rate, json_extract(snapshot,'$.labor') AS labor, coalesce(json_extract(snapshot,'$.contractor_materials'),0) AS contractor_materials`).
			Joins("LEFT JOIN transfer_act_links l ON l.completed_work_act_id=completed_work_acts.id LEFT JOIN transfer_acts t ON t.id=l.transfer_act_id").
			Where("completed_work_acts.agreement_id=?", a).Order("completed_work_acts.period DESC,completed_work_acts.id DESC").Scan(&list).Error
		if err == nil {
			changes, e := service.CompletedActChanges(db, a, 0)
			if e != nil {
				workError(w, e)
				return
			}
			for i := range list {
				// новый код chat: тот же ФОТ для строк ранее созданных актов.
				s := models.ActSnapshot{Hours: list[i].Hours, Rate: list[i].Rate}
				if e := service.CalculateCompletedActLabor(&s); e != nil {
					workError(w, e)
					return
				}
				list[i].Labor = s.Labor
				list[i].Changes = changes[list[i].ID]
			}
			workJSON(w, list)
			return
		}
	default:
		var act models.CompletedWorkAct
		err = db.Where("agreement_id=?", a).First(&act, id).Error
		if err == nil { // новый код chat: общее значение для предпросмотра и Excel
			err = service.ResolveActContractDate(db, &act)
		}
		if err == nil {
			if !strings.HasSuffix(r.Pattern, "/excel") {
				if e := service.CalculateCompletedActLabor(&act.Snapshot); e != nil {
					workError(w, e)
					return
				} // новый код chat
				act.Snapshot.Customer = service.CompletedActCustomer // новый код chat: в том числе для ранее сохранённых актов
				var ref TransferReference
				err = db.Table("transfer_acts t").Select("t.id AS transfer_id,t.number AS transfer_number,t.date AS transfer_date").Joins("JOIN transfer_act_links l ON l.transfer_act_id=t.id").Where("t.agreement_id=? AND l.completed_work_act_id=?", a, id).Scan(&ref).Error
				if err != nil {
					workError(w, err)
					return
				}
				changes, e := service.CompletedActChanges(db, a, id)
				if e != nil {
					workError(w, e)
					return
				}
				workJSON(w, struct {
					models.CompletedWorkAct
					TransferReference
					Changes []string `json:"changes,omitempty"`
				}{act, ref, changes[id]})
				return
			}
			var data []byte
			data, err = service.CompletedActExcel(act)
			if err == nil {
				w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
				w.Header().Set("Content-Disposition", "attachment")
				w.Write(data)
				return
			}
		}
	}
	workError(w, err)
}
