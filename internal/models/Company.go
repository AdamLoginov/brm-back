package models

// Company stores the single legal entity used throughout BRM.
type Company struct {
	ID                                        uint
	Revision                                  uint
	DirectorID                                uint
	Name, FullName, Director, Position        string
	INN, KPP, OGRN, OKPO                      string
	LegalAddress, PostalAddress, Phone, Email string
	Accounts                                  []CompanyAccount `gorm:"serializer:json"`
	// Legacy columns are read only until the first save of the accounts list.
	Bank, BIK, Account, Correspondent string `json:"-"`
}

type CompanyAccount struct {
	Bank, BIK, Account, Correspondent string
}
