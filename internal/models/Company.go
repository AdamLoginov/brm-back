package models

// Company stores the single legal entity used throughout BRM.
type Company struct {
	ID                                        uint
	Revision                                  uint
	Name, FullName, Director, Position        string
	INN, KPP, OGRN, OKPO                      string
	LegalAddress, PostalAddress, Phone, Email string
	Bank, BIK, Account, Correspondent         string
}
