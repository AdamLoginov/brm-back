// новый код chat: снимки актов и отдельные подписанты договора
package models

type ActSignatures struct {
	Passed   []StatementSigner `json:"passed"`
	Accepted []StatementSigner `json:"accepted"`
}
type ActSignerSettings struct {
	Migrated    bool          // новый код chat: прежний набор переносится в существующие цеха один раз
	AgreementID uint          `gorm:"primaryKey;autoIncrement:false"`
	Signatures  ActSignatures `gorm:"serializer:json"`
}
type ActMaterial struct {
	IsContractor bool     `json:"is_contractor"` // новый код chat
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	Number       string   `json:"number"`
	Unit         string   `json:"unit"`
	Quantity     int64    `json:"quantity"` // тысячные
	Price        *int64   `json:"price"`    // копейки
	Amount       int64    `json:"amount"`
	Points       []string `json:"points,omitempty"`
}
type ActSection struct {
	SourceHash   string        `json:"source_hash,omitempty"`   // новый код chat: версия содержимого сохранённой ведомости
	WorkshopID   uint          `json:"workshop_id,omitempty"`   // новый код chat
	WorkshopName string        `json:"workshop_name,omitempty"` // новый код chat: цех сохранённой ведомости
	DocumentID   uint          `json:"document_id"`
	Name         string        `json:"name"`
	Works        []string      `json:"works"`
	Hours        int64         `json:"hours"` // сотые
	Amount       int64         `json:"amount"`
	Materials    []ActMaterial `json:"materials"`
}
type ActSnapshot struct {
	SignerWorkshop      string        `json:"signer_workshop,omitempty"`    // новый код chat
	SignerWorkshopID    uint          `json:"signer_workshop_id,omitempty"` // новый код chat: идентификатор сохраняется при переименовании
	Construction        string        `json:"construction"`
	Object              string        `json:"object"`
	Date                string        `json:"date"`
	From                string        `json:"from"`
	To                  string        `json:"to"`
	Rate                int64         `json:"rate"`
	Contract            string        `json:"contract"`
	ContractDate        *string       `json:"contract_date,omitempty"` // новый код chat: nil только у старого снимка
	Customer            string        `json:"customer"`
	Signatures          ActSignatures `json:"signatures"`
	Sections            []ActSection  `json:"sections"`
	Materials           []ActMaterial `json:"materials"`
	Hours               int64         `json:"hours"`
	Labor               int64         `json:"labor"`
	ContractorMaterials int64         `json:"contractor_materials"` // новый код chat: включены в стоимость всех материалов
	MaterialTotal       int64         `json:"material_total"`
	Total               int64         `json:"total"`
}
type CompletedWorkAct struct {
	ID          uint        `json:"id"`
	AgreementID uint        `json:"-" gorm:"index"`
	Number      string      `json:"number"`
	Period      string      `json:"period"`
	Version     uint        `json:"version"`
	Snapshot    ActSnapshot `gorm:"serializer:json" json:"snapshot"`
}
