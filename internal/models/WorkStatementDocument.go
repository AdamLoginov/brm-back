// новый код chat: одна сохранённая ведомость на группу работ месячной книги.
package models

type WorkStatementDocument struct {
	ID            uint                 `json:"id"`
	Number        uint                 `json:"number" gorm:"default:0"` // новый код chat: номер документа в заголовке
	AgreementID   uint                 `gorm:"uniqueIndex:statement_source" json:"-"`
	BookID        uint                 `gorm:"uniqueIndex:statement_source" json:"book_id"`
	Kind          string               `gorm:"uniqueIndex:statement_source" json:"kind"`
	SourceID      uint                 `gorm:"uniqueIndex:statement_source" json:"source_id"`
	Title         string               `json:"title"`
	WorkshopName  string               `json:"workshop_name"` // новый код chat: подписи группы сохраняются вместе с ведомостью
	BlockName     string               `json:"block_name"`
	PositionLabel string               `json:"position_label"`
	Period        string               `json:"period"`
	Status        string               `gorm:"-" json:"status,omitempty"`
	Acts          []StatementActLink   `gorm:"-" json:"acts,omitempty"`  // новый код chat: ссылки на акты, включая исторические совпадения
	Stats         *StatementStatistics `gorm:"-" json:"stats,omitempty"` // новый код chat: итоги сохранённой ведомости
	Sheet         string               `json:"-"`
	Workbook      []byte               `json:"-"`
}

type StatementStatistics struct {
	Hours     float64 `json:"hours"`
	Works     int     `json:"works"`
	Materials int     `json:"materials"`
}

type StatementActLink struct {
	ID     uint   `json:"id"`
	Number string `json:"number"`
	Date   string `json:"date"`
}
