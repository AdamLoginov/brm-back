package models

import "gorm.io/gorm"

type AgreementFileCategory struct {
	gorm.Model
	Name     string
	ParentID uint `gorm:"index"`
	Priority int
}
type AgreementFile struct {
	gorm.Model
	AgreementID  uint `gorm:"index:idx_arch_folder;index:idx_arch_date"`
	CategoryID   uint `gorm:"index:idx_arch_folder"`
	Name         string
	DocumentDate string `gorm:"index:idx_arch_date"`
	Comment      string
	Version      uint
	AuthorID     uint
}
type AgreementFileVersion struct {
	gorm.Model
	FileID       uint `gorm:"uniqueIndex:idx_arch_version"`
	Number       uint `gorm:"uniqueIndex:idx_arch_version"`
	StoredFileID uint `gorm:"index"`
	AuthorID     uint
	Comment      string
}
