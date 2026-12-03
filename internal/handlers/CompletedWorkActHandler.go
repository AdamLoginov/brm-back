// новый код chat: операции с актами в пределах авторизованного договора
package handlers

import (
	"gorm.io/gorm"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"project/internal/service"
	"strings"
)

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
	case strings.HasSuffix(r.Pattern, "/signers"):
		var signatures models.ActSignatures
		if r.Method == "GET" {
			signatures, err = service.ActSigners(db, a)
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
				return tx.Save(&models.ActSignerSettings{AgreementID: a, Signatures: signatures}).Error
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
			workJSON(w, act)
			return
		}
	case r.Method == "DELETE":
		res := db.Where("agreement_id = ?", a).Delete(&models.CompletedWorkAct{}, id)
		err = res.Error
		if err == nil {
			if res.RowsAffected == 0 {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(204)
			return
		}
	case id == 0:
		list := []models.CompletedWorkAct{}
		err = db.Select("id,number,period,version").Where("agreement_id=?", a).Order("period DESC,id DESC").Find(&list).Error
		if err == nil {
			workJSON(w, list)
			return
		}
	default:
		var act models.CompletedWorkAct
		err = db.Where("agreement_id=?", a).First(&act, id).Error
		if err == nil {
			if !strings.HasSuffix(r.Pattern, "/excel") {
				workJSON(w, act)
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
