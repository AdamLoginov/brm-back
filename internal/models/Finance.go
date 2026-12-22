package models

type FinAccount struct {
	ID                                     uint
	Name, Organization, Bank, Number, Date string
	Cash, Archived                         bool
	Opening                                int64
}
type FinCategory struct {
	ID, Parent       uint
	Name             string
	Income, Archived bool
}
type FinPlan struct {
	ID, Account, Agreement, Supplier, Employee, Category uint
	Name, Date, Comment                                  string
	Amount                                               int64
	Income, Closed                                       bool
}
type FinSeries struct {
	Next                                   string `gorm:"-"`
	ID                                     uint
	Plan                                   FinPlan `gorm:"serializer:json"`
	Period, Until, Weekend, Stop           string
	Every, Count, Day, Week, Weekday, Days int
	Paused                                 bool
}
type FinException struct {
	ID     uint
	Series uint   `gorm:"uniqueIndex:fin_slot"`
	Origin string `gorm:"uniqueIndex:fin_slot"`
	Plan   uint
}
type FinPayment struct {
	ID, Plan, Account uint
	Date              string
	Amount            int64
}
type FinAdjustment struct {
	ID, Account, Target uint
	Date, Comment       string
	Amount              int64
}
type FinFile struct {
	ID, Plan, Series uint
	Name             string
	Data             []byte `json:"-"`
}
