package handlers

import (
	"cmp"
	"gorm.io/gorm"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"strings"
	"time"
)

func resolveOrderSupplier(tx *gorm.DB, order *models.Order) error {
	var supplier models.Suplers
	name := strings.Join(strings.Fields(order.SupplierName), " ")
	if order.SupplierID != nil {
		if *order.SupplierID == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := tx.First(&supplier, *order.SupplierID).Error; err != nil {
			return err
		}
	} else if name != "" {
		var list []models.Suplers
		if err := tx.Select("id", "name", "marketplace").Order("id").Find(&list).Error; err != nil {
			return err
		}
		for _, s := range list {
			if strings.EqualFold(strings.Join(strings.Fields(s.Name), " "), name) {
				supplier = s
				break
			}
		}
		if supplier.ID == 0 {
			supplier.Name = name
			if err := tx.Create(&supplier).Error; err != nil {
				return err
			}
		}
	} else {
		order.SupplierName = ""
		return setOrderDelivery(order, false)
	}
	order.SupplierID = &supplier.ID
	order.SupplierName = supplier.Name
	return setOrderDelivery(order, supplier.Marketplace)
}

func setOrderDelivery(order *models.Order, marketplace bool) error {
	if marketplace {
		order.MarketplaceNumber = strings.TrimSpace(order.MarketplaceNumber)
	} else {
		order.MarketplaceNumber = ""
	}
	for i := range order.Materials {
		item := &order.Materials[i]
		if !marketplace {
			item.DeliveryDate = ""
			continue
		}
		if item.DeliveryDate == "" {
			item.DeliveryDate = order.DeliveryDate
		}
		if item.DeliveryDate != "" {
			if _, err := time.Parse("2006-01-02", item.DeliveryDate); err != nil {
				return err
			}
		}
	}
	if marketplace {
		order.DeliveryDate = ""
	}
	return nil
}

type supplierPurchase struct {
	MarketplaceNumber                         string
	ID                                        uint
	CreatedAt                                 time.Time
	Agreement                                 string
	DeliveryDate, Recipient, Comment, Message string
	IsPaid, Status, Manual, Cancelled         bool
	AgreementID, AttachmentID                 uint
	Items                                     []purchaseItem
}
type purchaseItem struct {
	ID                       uint
	Category, URL, Comment    string
	Price                    float64
	Name, Unit, DeliveryDate string
	Quantity                 float64
	Received                 bool
}

func supplierPurchases(r *http.Request, id uint) ([]supplierPurchase, error) {
	s, _ := access.From(r.Context())
	ids := s.IDs("orders")
	out := []supplierPurchase{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []models.Order
	db := database.DB
	legacy := db.Unscoped().Model(&models.ManagerCard{}).Select("id").Where("supplier_id = ?", id)
	err := db.Where("agreement_id IN ?", ids).Where("(supplier_id = ? OR (supplier_id IS NULL AND manager_card_id IN (?)))", id, legacy).Preload("Agreement").Preload("Materials.Materials").Order("created_at DESC, id DESC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, o := range rows {
		a := o.Agreement
		p := supplierPurchase{
			MarketplaceNumber: o.MarketplaceNumber,
			ID: o.ID, CreatedAt: o.CreatedAt, Agreement: strings.TrimSpace(a.Number + " " + a.Name),
			DeliveryDate: o.DeliveryDate, Recipient: o.Recipient, Comment: o.Comment, Message: o.Message,
			IsPaid: o.IsPaid, Status: o.Status, Manual: o.Manual, Cancelled: o.Cancelled, AgreementID: o.AgreementID, AttachmentID: o.AttachmentID,
		}
		for _, m := range o.Materials {
			i := purchaseItem{
				ID: m.ID, Quantity: m.Quanity, Name: m.ItemName, Unit: m.Unit, DeliveryDate: m.DeliveryDate,
				Received: m.Received, Price: m.PriceOrder, Category: cmp.Or(m.ExpenseCategoryName, m.Category), URL: m.ProductURL, Comment: m.Comment,
			}
			if !o.Manual {
				i.Name = m.Materials.Name
				i.Unit = m.Materials.TypeUnit
			}
			p.Items = append(p.Items, i)
		}
		out = append(out, p)
	}
	return out, nil
}
