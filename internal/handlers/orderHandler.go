package handlers

import (
	"encoding/json"
	"net/http"
	"project/internal/database"
	"project/internal/models"
)

func GetAgreementOrderHandler(w http.ResponseWriter, r *http.Request) {
	var agreementId = r.PathValue("id")
	var orders []models.Order
	if err := database.DB.Where("agreement_id=?", agreementId).Preload("ManagerCard.Suplers").Preload("Materials.Materials").Find(&orders).Error; err != nil {
		http.Error(w, "Ошибка в получении данных", http.StatusBadRequest)
		return
	}
	var supplierIDs []uint
	for _, order := range orders {
		if order.SupplierID != nil {
			supplierIDs = append(supplierIDs, *order.SupplierID)
		}
	}
	if len(supplierIDs) > 0 {
		var ids []uint
		if err := database.DB.Model(&models.Suplers{}).Where("id IN ? AND marketplace = ?", supplierIDs, true).Pluck("id", &ids).Error; err != nil {
			http.Error(w, "Не удалось проверить поставщиков", 500)
			return
		}
		market := make(map[uint]bool)
		for _, id := range ids {
			market[id] = true
		}
		for i, order := range orders {
			if order.SupplierID != nil {
				orders[i].Marketplace = market[*order.SupplierID]
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(orders)
}

func GetAgreementOrderDetailHandler(w http.ResponseWriter, r *http.Request) {
	var orderId = r.PathValue("id")
	var order models.Order

	if err := database.DB.Preload("Materials.Materials.Estimate").Preload("ManagerCard").First(&order, orderId).Error; err != nil {
		http.Error(w, "Ошибка в получении данных", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	var invoice models.Attachment
	if order.AttachmentID != 0 {
		database.DB.Select("file_name").First(&invoice, order.AttachmentID)
	}
	json.NewEncoder(w).Encode(struct {
		models.Order
		InvoiceName string `json:"invoice_name"`
	}{order, invoice.FileName})
}

func CreateOrderHandler(w http.ResponseWriter, r *http.Request) {
	var order models.Order

	if err := json.NewDecoder(r.Body).Decode(&order); err != nil {
		http.Error(w, "Ошибка в получении данных", http.StatusBadRequest)
		return
	}

	tx := database.ForRequest(r).Begin()
	if tx.Error != nil {
		http.Error(w, "Ошибка инициализации транзакции", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	if order.ManagerCardID != nil && *order.ManagerCardID != 0 && !order.Manual {
		var manager models.ManagerCard
		if tx.First(&manager, *order.ManagerCardID).Error != nil {
			http.Error(w, "Контакт не найден", http.StatusBadRequest)
			return
		}
		order.SupplierID = &manager.SupplierID
	} else {
		order.ManagerCardID = nil
	}
	if err := resolveOrderSupplier(tx, &order); err != nil {
		http.Error(w, "Не удалось определить поставщика", http.StatusBadRequest)
		return
	}
	if order.Manual {
		createManualOrder(w, tx, order)
		return
	}
	if order.SupplierID == nil || order.AgreementID == 0 {
		http.Error(w, "Укажите договор и поставщика", http.StatusBadRequest)
		return
	}
	order.IsPaid = false
	order.Cancelled = false
	order.AttachmentID = 0
	order.ID = 0
	order.Agreement = models.Agreement{}
	order.ManagerCard = models.ManagerCard{}
	order.Dialog = models.Dialog{}
	for i := range order.Materials {
		item := &order.Materials[i]
		if item.MaterialID == nil || *item.MaterialID == 0 {
			http.Error(w, "Выберите товар", http.StatusBadRequest)
			return
		}
		item.ExpenseCategoryID, item.ExpenseCategoryName = 0, ""
		item.ItemName, item.Unit, item.Category, item.ProductURL = "", "", "", ""
		order.Materials[i].ID = 0
		order.Materials[i].Received = false
		order.Materials[i].ReceivedQty = 0
		order.Materials[i].StockRefs = ""
		order.Materials[i].MtrPosted = false
		order.Materials[i].OrderID = 0
		order.Materials[i].Order = models.Order{}
		order.Materials[i].Materials = models.Materials{}
	}
	if err := tx.Omit("Agreement", "ManagerCard", "Dialog", "Materials.Materials", "Materials.Order").Create(&order).Error; err != nil {
		http.Error(w, "Не получилось сохранить данные в базу данных", http.StatusBadRequest)
		return
	}

	if err := tx.Commit().Error; err != nil {
		http.Error(w, "Не удалось зафиксировать изменения в БД", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.Response{Message: "Заказ успешно создан!"})
}
