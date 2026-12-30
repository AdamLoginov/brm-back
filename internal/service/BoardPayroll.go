package service

import (
	"gorm.io/gorm"
	"project/internal/access"
	"project/internal/models"
	"time"
)

func BoardHours(status string) int64 {
	h := parseSalaryDecimal(status)
	if h.Sign() <= 0 {
		return 0
	}
	v, _ := h.Float64()
	if v > 24 {
		return 0
	}
	return int64(v*100 + 0.5)
}
func BoardPayroll(db *gorm.DB, ids []uint, from, to, today string) ([]DashboardRow, error) {
	var months []models.TimeSheetMonth
	err := access.Scope(db, "accruals", "agreement_id").Where("agreement_id IN ? AND printf('%04d-%02d',year,month) between ? and ?", ids, from, to).Preload("Employees", func(t *gorm.DB) *gorm.DB { return t.Select("id,surname,name,middle_name,salary_rate") }).Preload("TimeSheets").Find(&months).Error
	if err != nil {
		return nil, err
	}
	var rows []DashboardRow
	for _, m := range months {
		start := time.Date(int(m.Year), time.Month(m.Month), 1, 0, 0, 0, 0, time.UTC)
		var days []DashboardDay
		for d := start; d.Month() == start.Month(); d = d.AddDate(0, 0, 1) {
			days = append(days, DashboardDay{Date: d.Format(time.DateOnly)})
		}
		row := DashboardRow{DashboardAgreement: DashboardAgreement{ID: m.AgreementID, Name: start.Format(time.DateOnly)}}
		if err = dashboardSalary(db, m, &row, days, today); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}
