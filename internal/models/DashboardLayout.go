package models

// Each versioned layout owns its widget configuration as one atomic JSON document.
type DashboardLayout struct {
	ID     uint
	UserID uint   `gorm:"uniqueIndex:personal_board;not null"`
	Name   string `gorm:"uniqueIndex:personal_board;not null"`
	Config string `gorm:"type:text;not null"`
}
