// новый код chat: сводка главной страницы, только чтение
package service

import (
	"encoding/json"
	"gorm.io/gorm"
	"math/big"
	"project/internal/access" // новый код chat: BRM-1
	"project/internal/models"
	"strings"
	"time"
)

type DashboardAgreement struct {
	ID   uint
	Name string
}
type DashboardRow struct {
	DashboardAgreement
	MonthID                                                 uint
	People, Approved, Pending, MissingRate                  int
	Hours                                                   float64
	Payable, ApprovedAmount, Expense, Refund, AllowanceDebt int64
}
type DashboardDay struct {
	ActualKopecks               int64
	Date                        string
	People, Marks, Absent, Sick int
	Hours                       float64
}
type Dashboard struct {
	ForecastDaily   int64
	ForecastMissing int
	Agreements  []DashboardAgreement
	Rows        []DashboardRow
	Days        []DashboardDay
	People      int
	Overdue     int64
	BalanceDate string
}

func dashboardSalary(db *gorm.DB, m models.TimeSheetMonth, row *DashboardRow, days []DashboardDay, today string) error {
	saved, err := loadSalaryApproval(db, m.AgreementID, m.ID)
	if err != nil {
		return err
	}
	var current []SalaryAccrualWithDebts
	approved := map[uint]SalaryAccrualWithDebts{}
	if saved != nil {
		for _, r := range saved.Accruals {
			approved[r.EmployeeCardID] = r
		}
	} else {
		base, err := salaryRowsForMonth(m)
		if err != nil {
			return err
		}
		calc, err := salaryWithAdjustments(db, m.AgreementID, m.ID, base)
		if err != nil {
			return err
		}
		current = calc.Accruals
		var snapshots []models.SalaryApproval
		if err = db.Select("snapshot").Where("agreement_id=? and time_sheet_month_id=? and active_employee_key is not null", m.AgreementID, m.ID).Find(&snapshots).Error; err != nil {
			return err
		}
		for _, s := range snapshots {
			var summary SalaryDebtSummary
			if err = json.Unmarshal([]byte(s.Snapshot), &summary); err != nil {
				return err
			}
			for _, r := range summary.Accruals {
				approved[r.EmployeeCardID] = r
			}
		}
	}
	marks := make(map[uint][]models.TimeSheet)
	for _, mark := range m.TimeSheets {
		marks[mark.EmployeeCardID] = append(marks[mark.EmployeeCardID], mark)
	}
	for _, r := range current {
		if _, ok := approved[r.EmployeeCardID]; ok {
			continue
		}
		row.Pending++
		addDashboardActual(days, marks[r.EmployeeCardID], r.PayableKopecks, today)
		row.Payable += r.PayableKopecks
		if r.SalaryRateKopecks == 0 && parseSalaryDecimal(r.TotalHours).Sign() > 0 {
			row.MissingRate++
		}
	}
	for _, r := range approved {
		entries := r.Detail.TimeSheets
		if len(entries) == 0 {
			entries = marks[r.EmployeeCardID]
		}
		addDashboardActual(days, entries, r.PayableKopecks, today)
		row.Approved++
		row.ApprovedAmount += r.PaymentKopecks
		row.Payable += r.PayableKopecks
	}
	return nil
}

// Распределяем месячное «Итого» по часам. Округляем накопленную долю,
// чтобы последняя точка совпадала с начислениями до копейки.
func addDashboardActual(days []DashboardDay, entries []models.TimeSheet, payable int64, today string) {
	if payable == 0 || len(days) == 0 {
		return
	}
	hours := make(map[string]*big.Rat)
	total := new(big.Rat)
	for _, entry := range entries {
		date, err := time.Parse("2006-01-02", entry.Date)
		if err != nil || date.Day() > len(days) || days[date.Day()-1].Date != entry.Date {
			continue
		}
		h := parseSalaryDecimal(entry.Status)
		if h.Sign() <= 0 || h.Cmp(big.NewRat(24, 1)) > 0 {
			continue
		}
		total.Add(total, h)
		if hours[entry.Date] == nil {
			hours[entry.Date] = new(big.Rat)
		}
		hours[entry.Date].Add(hours[entry.Date], h)
	}
	elapsed := new(big.Rat)
	var amount int64
	for i := range days {
		if total.Sign() == 0 {
			// Корректировки без часов отражаем на дату сводки или в конце месяца.
			if days[i].Date >= today || i == len(days)-1 {
				amount = payable
			}
		} else if h := hours[days[i].Date]; h != nil {
			elapsed.Add(elapsed, h)
			share := new(big.Rat).Quo(elapsed, total)
			share.Mul(share, big.NewRat(payable, 1))
			rounded, _ := new(big.Int).SetString(share.FloatString(0), 10)
			amount = rounded.Int64()
		}
		days[i].ActualKopecks += amount
	}
}

func ReadDashboard(db *gorm.DB, start, today time.Time, agreement, user uint) (Dashboard, error) {
	end := start.AddDate(0, 1, 0)
	cutoff := end
	if today.Before(cutoff) {
		cutoff = today
	}
	result := Dashboard{Rows: []DashboardRow{}, BalanceDate: cutoff.AddDate(0, 0, -1).Format("2006-01-02")}
	dayPeople := map[string]map[uint]bool{}
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		result.Days = append(result.Days, DashboardDay{Date: key})
		dayPeople[key] = map[uint]bool{}
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := access.Scope(tx, "", "id").Model(&models.Agreement{}).Select("id, coalesce(nullif(short_name,''),name) as name").Order("name,id").Find(&result.Agreements).Error; err != nil {
			return err
		}
		people := map[uint]bool{}
		shiftRates := map[uint]int64{}
		for _, a := range result.Agreements {
			if agreement != 0 && agreement != a.ID {
				continue
			}
			row := DashboardRow{DashboardAgreement: a}
			members := map[uint]bool{}
			var months []models.TimeSheetMonth
			if err := tx.Preload("Employees", func(q *gorm.DB) *gorm.DB { return q.Select("id", "surname", "name", "middle_name", "salary_rate") }).Preload("TimeSheets").Where("agreement_id=? AND year=? AND month=?", a.ID, start.Year(), int(start.Month())).Find(&months).Error; err != nil {
				return err
			}
			for _, m := range months {
				// новый код chat: каждый показатель принадлежит своему разделу.
				permissions, restricted := access.From(tx.Statement.Context)
				if !restricted || permissions.Any(a.ID, "timesheet", "accruals", "daily-allowance") {
					row.MonthID = m.ID
				} // новый код chat: ссылка на разрешённый раздел.
				if !restricted || permissions.Allows(a.ID, "accruals") {
					for _, employee := range m.Employees {
						rate := employeeShiftRate(m, employee)
						if prev, exists := shiftRates[employee.ID]; !exists || rate > prev {
							shiftRates[employee.ID] = rate
						}
					}
					if err := dashboardSalary(tx, m, &row, result.Days, today.Format("2006-01-02")); err != nil {
						return err
					}
				}
				if restricted && !permissions.Allows(a.ID, "timesheet") {
					continue
				}
				for _, mark := range m.TimeSheets {
					date, err := time.Parse("2006-01-02", mark.Date)
					set, ok := dayPeople[mark.Date]
					if err != nil || !ok || strings.TrimSpace(mark.Status) == "" {
						continue
					}
					day := &result.Days[date.Day()-1]
					day.Marks++
					switch mark.Status {
					case "П":
						day.Absent++
					case "Б":
						day.Sick++
					}
					h := parseSalaryDecimal(mark.Status)
					if h.Sign() == 0 || h.Cmp(big.NewRat(24, 1)) > 0 {
						continue
					}
					hours, _ := h.Float64()
					row.Hours += hours
					day.Hours += hours
					people[mark.EmployeeCardID] = true
					members[mark.EmployeeCardID] = true
					set[mark.EmployeeCardID] = true
				}
			}
			row.People = len(members)
			if err := access.Scope(tx, "expenses", "agreement_id").Model(&models.Expenses{}).Select("coalesce(sum(cast(round(price*100) as integer)),0) as expense, coalesce(sum(case when account='employee' and coalesce(is_reimbursed,0)=0 then cast(round(price*100) as integer) else 0 end),0) as refund").Where("agreement_id=? and substr(coalesce(nullif(expense_date,''),created_at),1,7)=?", a.ID, start.Format("2006-01")).Row().Scan(&row.Expense, &row.Refund); err != nil {
				return err
			}
			if permissions, restricted := access.From(tx.Statement.Context); !restricted || permissions.Allows(a.ID, "daily-allowance") {
				if err := tx.Raw(`select coalesce(sum(-balance),0) from (select sum(amount) balance from (
 select employee_card_id, -amount_kopecks amount from daily_allowance_accruals where agreement_id=? and deleted_at is null and date<?
 union all select employee_card_id, amount_kopecks from daily_allowance_payments where agreement_id=? and deleted_at is null and date<?)
 group by employee_card_id having sum(amount)<0)`, a.ID, cutoff.Format("2006-01-02"), a.ID, cutoff.Format("2006-01-02")).Row().Scan(&row.AllowanceDebt); err != nil {
					return err
				}
			}
			result.Rows = append(result.Rows, row)
		}
		result.People = len(people)
		for _, rate := range shiftRates {
			if rate == 0 {
				result.ForecastMissing++
				continue
			}
			if rate > maxSalaryKopecks/int64(len(result.Days))-result.ForecastDaily {
				return ErrSalaryAmountOverflow
			}
			result.ForecastDaily += rate
		}
		for i := range result.Days {
			result.Days[i].People = len(dayPeople[result.Days[i].Date])
		}
		return tx.Model(&models.Task{}).Where("status=false AND due_date<>'' AND due_date<? AND (exists(select 1 from task_assignees ta where ta.task_id=tasks.id and ta.user_id=?) or (to_user_id=? and not exists(select 1 from task_assignees ta where ta.task_id=tasks.id)))", today.Format("2006-01-02"), user, user).Count(&result.Overdue).Error
	})
	return result, err
}
