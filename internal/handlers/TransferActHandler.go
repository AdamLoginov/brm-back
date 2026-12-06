// новый код chat: документы передачи работ внутри договора.
package handlers

import (
	"gorm.io/gorm"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"project/internal/service"
	"strings"
)

// новый код chat: редактирование подписантов независимо от документа.
func TransferSignersHandler(w http.ResponseWriter, r *http.Request) {
	a := workAgreement(w, r)
	if a == 0 {
		return
	}
	db := database.ForRequest(r)
	var settings models.TransferSignerSettings
	var err error
	if r.Method == http.MethodGet {
		settings, err = service.TransferSigners(db, a)
	} else {
		if !workDecode(w, r, &settings) {
			return
		}
		settings.AgreementID = a
		settings.ContractorSigner = strings.TrimSpace(settings.ContractorSigner)
		settings.CustomerSigner = strings.TrimSpace(settings.CustomerSigner)
		err = service.WorkTransaction(db, a, func(tx *gorm.DB) error { return tx.Save(&settings).Error })
	}
	if err != nil {
		workError(w, err)
		return
	}
	workJSON(w, settings)
}

func TransferActHandler(w http.ResponseWriter, r *http.Request) {
	a := workAgreement(w, r)
	if a == 0 {
		return
	}
	db := database.ForRequest(r)
	id := workID(r, "transferId")
	if r.PathValue("transferId") != "" && id == 0 {
		http.Error(w, "Некорректный акт передачи", 400)
		return
	}
	var err error
	switch r.Method {
	case "POST", "PUT":
		var in service.TransferInput
		if !workDecode(w, r, &in) {
			return
		}
		var d models.TransferAct
		d, err = service.SaveTransfer(db, a, id, in, strings.HasSuffix(r.Pattern, "/refresh"))
		if err == nil {
			workJSON(w, d)
			return
		}
	case "DELETE":
		err = service.DeleteTransfer(db, a, id)
		if err == nil {
			w.WriteHeader(204)
			return
		}
	case "GET":
		if id == 0 {
			list := []models.TransferAct{}
			err = db.Where("agreement_id=?", a).Order("period DESC, id DESC").Find(&list).Error
			// новый код chat: суммы в списке учитывают прежние сохранённые снимки по тем же правилам.
			if err == nil {
				for i := range list {
					if err = service.CalculateTransferWork(&list[i]); err != nil {
						break
					}
					list[i].Sources = nil
					list[i].WorkRows = nil
				}
			}
			if err == nil {
				workJSON(w, list)
				return
			}
		} else {
			var d models.TransferAct
			d, err = service.ReadTransfer(db, a, id)
			if err == nil {
				if !strings.HasSuffix(r.Pattern, "/excel") {
					workJSON(w, d)
					return
				}
				var file []byte
				file, err = service.TransferExcel(d)
				if err == nil {
					w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
					w.Header().Set("Content-Disposition", "attachment")
					w.Write(file)
					return
				}
			}
		}
	}
	workError(w, err)
}
