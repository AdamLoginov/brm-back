// новый код chat: акт передачи хранит реквизиты и снимки прикреплённых актов.
package models

type TransferAct struct {
	ID             uint   `json:"id"`
	AgreementID    uint   `gorm:"uniqueIndex:transfer_number" json:"-"`
	Number         uint32 `gorm:"uniqueIndex:transfer_number" json:"number"`
	Period         string `json:"period"`
	Date           string `json:"date"`
	Version        uint   `json:"version"`
	TransferFields `gorm:"embedded"`
	Sources        []TransferSource `gorm:"serializer:json" json:"sources"`
	WorkRows       []TransferSource `gorm:"-" json:"work_rows,omitempty"` // новый код chat: часы и стоимость по каждой ставке
	Hours          int64            `json:"hours"`
	Labor          int64            `json:"labor"`
	Total          int64            `json:"total"`
	VAT            int64            `json:"vat"`
	Count          int              `json:"count"`
	Changed        bool             `gorm:"-" json:"changed"`
	Words          string           `json:"words"`
}
type TransferFields struct {
	Contractor       string `json:"contractor"`
	Customer         string `json:"customer"`
	Basis            string `json:"basis"`
	ContractorSigner string `json:"contractor_signer"`
	CustomerSigner   string `json:"customer_signer"`
	WorkDescription  string `json:"work_description"`
	Materials        int64  `json:"materials"`
}
type TransferSource struct {
	ContractorMaterials int64  `json:"contractor_materials"` // новый код chat
	ID                  uint   `json:"id"`
	Version             uint   `json:"version"`
	Number              string `json:"number"`
	Rate                int64  `json:"rate"`
	Hours               int64  `json:"hours"`
	Labor               int64  `json:"labor"`
}
type TransferActLink struct {
	CompletedWorkActID uint `gorm:"primaryKey;autoIncrement:false"`
	TransferActID      uint `gorm:"index;not null"`
}

// новый код chat: подписанты новых актов передачи по договору.
type TransferSignerSettings struct {
	AgreementID      uint   `gorm:"primaryKey;autoIncrement:false" json:"-"`
	ContractorSigner string `json:"contractor_signer"`
	CustomerSigner   string `json:"customer_signer"`
}
