// новый код chat: одна сохранённая ведомость на группу работ месячной книги.
package models

type WorkStatementDocument struct {
	ID            uint   `json:"id"`
	AgreementID   uint   `gorm:"uniqueIndex:statement_source" json:"-"`
	BookID        uint   `gorm:"uniqueIndex:statement_source" json:"book_id"`
	Kind          string `gorm:"uniqueIndex:statement_source" json:"kind"`
	SourceID      uint   `gorm:"uniqueIndex:statement_source" json:"source_id"`
	Title         string `json:"title"`
	WorkshopName  string `json:"workshop_name"` // новый код chat: подписи группы сохраняются вместе с ведомостью
	BlockName     string `json:"block_name"`
	PositionLabel string `json:"position_label"`
	Period        string `json:"period"`
	Status        string `gorm:"-" json:"status,omitempty"`
	Sheet         string `json:"-"`
	Workbook      []byte `json:"-"`
}
