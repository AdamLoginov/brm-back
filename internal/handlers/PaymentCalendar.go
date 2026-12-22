package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"mime"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"strconv"
	"strings"
	"time"
)

type finRow struct {
	models.FinPlan
	Series uint
	Origin string
}
type finance struct {
	Accounts                         []models.FinAccount
	Categories                       []models.FinCategory
	Plans                            []finRow
	Series                           []models.FinSeries
	Payments                         []models.FinPayment
	Adjustments                      []models.FinAdjustment
	Files                            []models.FinFile
	Agreements, Employees, Suppliers []finChoice
	Balance                          bool
	Today                            string
	rights                           access.EmployeePermissions
	allowed                          map[uint]bool
	plans                            map[uint]models.FinPlan
	rules                            map[uint]models.FinSeries
	slots                            map[string]models.FinException
}
type finChoice struct {
	ID   uint
	Name string
}

func slot(id uint, date string) string { return fmt.Sprint(id, "/", date) }
func (f *finance) load(db *gorm.DB, scope access.Snapshot, through string) error {
	f.allowed = map[uint]bool{0: true}
	f.plans = map[uint]models.FinPlan{}
	f.rules = map[uint]models.FinSeries{}
	f.slots = map[string]models.FinException{}
	f.Balance = f.rights.CalendarBalance
	var agreements []finChoice
	if err := db.Model(&models.Agreement{}).Select("id, name || ' № ' || number as name").Scan(&agreements).Error; err != nil {
		return err
	}
	for _, a := range agreements {
		if scope.Allows(a.ID, "") {
			f.allowed[a.ID] = true
			f.Agreements = append(f.Agreements, a)
		} else {
			f.Balance = false
		}
	}
	if f.rights.ViewEmployees {
		if err := db.Model(&models.EmployeeCard{}).Select("id, coalesce(surname,'') || ' ' || name || ' ' || coalesce(middle_name,'') as name").Scan(&f.Employees).Error; err != nil {
			return err
		}
	}
	if err := db.Model(&models.Suplers{}).Select("id,name").Scan(&f.Suppliers).Error; err != nil {
		return err
	}
	var plans []models.FinPlan
	var rules []models.FinSeries
	var exceptions []models.FinException
	var files []models.FinFile
	for _, dest := range []any{&f.Accounts, &f.Categories, &plans, &rules, &exceptions} {
		if err := db.Find(dest).Error; err != nil {
			return err
		}
	}
	links := map[uint]models.FinException{}
	for _, e := range exceptions {
		f.slots[slot(e.Series, e.Origin)] = e
		links[e.Plan] = e
	}
	for _, p := range plans {
		if !f.allowed[p.Agreement] {
			f.Balance = false
			continue
		}
		f.plans[p.ID] = p
		e := links[p.ID]
		f.Plans = append(f.Plans, finRow{p, e.Series, e.Origin})
	}
	for _, r := range rules {
		if !f.allowed[r.Plan.Agreement] {
			f.Balance = false
			continue
		}
		f.rules[r.ID] = r
		if r.Paused {
			f.Series = append(f.Series, r)
			continue
		}
		// Find the next scheduled date even if it is outside the visible range.
		occurrences(r, "2200-12-31", func(origin, date string, _ int) bool {
			if _, ok := f.slots[slot(r.ID, origin)]; !ok {
				if r.Next == "" && date >= f.Today {
					r.Next = date
				}
				if origin > through {
					return false
				}
				p := r.Plan
				p.Date = date
				f.Plans = append(f.Plans, finRow{p, r.ID, origin})
			}
			return len(f.Plans) <= 200000
		})
		f.Series = append(f.Series, r)
		if len(f.Plans) > 200000 {
			return errors.New("Слишком большой период")
		}
	}
	var paid []models.FinPayment
	if err := db.Find(&paid).Error; err != nil {
		return err
	}
	for _, p := range paid {
		if _, ok := f.plans[p.Plan]; ok {
			f.Payments = append(f.Payments, p)
		}
	}
	if err := db.Omit("Data").Find(&files).Error; err != nil {
		return err
	}
	for _, v := range files {
		if f.plans[v.Plan].ID != 0 || f.rules[v.Series].ID != 0 {
			f.Files = append(f.Files, v)
		}
	}
	if f.Balance {
		return db.Find(&f.Adjustments).Error
	}
	for i := range f.Accounts {
		f.Accounts[i].Opening = 0
	}
	return nil
}

type finCommand struct {
	Action, Scope, Origin string
	ID, Series            uint
	Plan                  models.FinPlan
	Rule                  models.FinSeries
	Account               models.FinAccount
	Category              models.FinCategory
	Payment               models.FinPayment
	Adjustment            models.FinAdjustment
	Done                  bool
	Files                 []struct {
		Name string
		Data []byte
	}
}

var invalidFin = errors.New("Проверьте поля, права доступа и актуальность операции")

const finLimit int64 = 9000000000000

func (f *finance) account(id uint, date string) bool {
	for _, a := range f.Accounts {
		if a.ID == id {
			return !a.Archived && a.Date <= date
		}
	}
	return false
}
func hasChoice(rows []finChoice, id uint) bool {
	for _, r := range rows {
		if r.ID == id {
			return true
		}
	}
	return id == 0
}
func (f *finance) valid(p models.FinPlan) bool {
	if strings.TrimSpace(p.Name) == "" || p.Amount <= 0 || p.Amount > finLimit || !finDate(p.Date) || !f.account(p.Account, p.Date) || !f.allowed[p.Agreement] || !hasChoice(f.Suppliers, p.Supplier) || !hasChoice(f.Employees, p.Employee) {
		return false
	}
	for _, c := range f.Categories {
		if c.ID == p.Category {
			return !c.Archived && c.Income == p.Income
		}
	}
	return p.Category == 0
}
func (f *finance) write(db *gorm.DB, c finCommand) error {
	a := f.rights
	switch c.Action {
	case "account":
		v := c.Account
		if !a.CalendarManage || !f.Balance || !finDate(v.Date) || strings.TrimSpace(v.Name) == "" || strings.TrimSpace(v.Organization) == "" || v.Opening > finLimit || v.Opening < -finLimit {
			return invalidFin
		}
		if v.ID != 0 {
			var old models.FinAccount
			if db.First(&old, v.ID).Error != nil || old.Opening != v.Opening || old.Date != v.Date {
				return invalidFin
			}
		}
		return db.Save(&v).Error
	case "adjust":
		v := c.Adjustment
		v.ID = 0
		if !a.CalendarManage || !f.Balance || !finDate(v.Date) || v.Date > f.Today || !f.account(v.Account, v.Date) || v.Amount == 0 || v.Amount > finLimit || v.Amount < -finLimit || v.Target == v.Account ||
			(v.Target != 0 && (v.Amount < 0 || !f.account(v.Target, v.Date))) {
			return invalidFin
		}
		return db.Create(&v).Error
	case "category":
		v := c.Category
		if !a.CalendarManage || strings.TrimSpace(v.Name) == "" {
			return invalidFin
		}
		if v.ID != 0 {
			var old models.FinCategory
			if db.First(&old, v.ID).Error != nil || old.Income != v.Income {
				return invalidFin
			}
		}
		if v.Parent != 0 {
			var parent models.FinCategory
			if db.First(&parent, v.Parent).Error != nil || parent.ID == v.ID || parent.Income != v.Income || parent.Parent != 0 {
				return invalidFin
			}
			for _, child := range f.Categories {
				if v.ID != 0 && child.Parent == v.ID {
					return invalidFin
				}
			}
		}
		return db.Save(&v).Error
	}
	var row finRow
	if c.ID != 0 || c.Series != 0 {
		for _, v := range f.Plans {
			if (c.ID != 0 && v.ID == c.ID) || (c.ID == 0 && v.Series == c.Series && v.Origin == c.Origin) {
				row = v
				break
			}
		}
		if c.ID == 0 && row.ID != 0 {
			// A concurrent request has already materialized this occurrence.
			return invalidFin
		}
		if row.Name == "" && !(c.ID == 0 && c.Origin == "" && f.rules[c.Series].ID != 0 && a.CalendarRepeat) {
			return invalidFin
		}
	}
	if row.Series != 0 {
		c.Series = row.Series
		c.Origin = row.Origin
	} else if c.ID != 0 {
		c.Series = 0
	}
	rule := f.rules[c.Series]
	p := c.Plan
	p.ID = 0
	p.Closed = false
	if c.Action == "pause" || c.Action == "finish" {
		if !a.CalendarRepeat || rule.ID == 0 {
			return invalidFin
		}
		if c.Action == "pause" {
			rule.Paused = !rule.Paused
		} else {
			if rule.Stop != "" && rule.Stop <= f.Today {
				return invalidFin
			}
			rule.Stop = f.Today
		}
		return db.Save(&rule).Error
	}
	creating := c.ID == 0 && c.Series == 0
	if c.Action == "save" {
		if !f.valid(p) || creating && !a.CalendarCreate || !creating && !a.CalendarEdit {
			return invalidFin
		}
		if c.Rule.Period != "" && creating || rule.ID != 0 && (c.Scope == "all" || c.Scope == "future") {
			if !a.CalendarRepeat || !creating && p.Agreement != rule.Plan.Agreement || c.Done {
				return invalidFin
			}
			r := c.Rule
			r.Plan = p
			r.ID = rule.ID
			r.Paused = rule.Paused
			r.Stop = rule.Stop
			if !validRule(r) {
				return invalidFin
			}
			if c.Scope == "future" && !creating {
				if row.Origin == "" || p.Date < row.Origin {
					return invalidFin
				}
				if r.Count > 0 && r.Count == rule.Count {
					occurrences(rule, row.Origin, func(origin, date string, index int) bool {
						if origin == row.Origin {
							r.Count -= index - 1
						}
						return true
					})
				}
				rule.Stop = row.Origin
				if err := db.Save(&rule).Error; err != nil {
					return err
				}
				r.ID = 0
			}
			if err := db.Save(&r).Error; err != nil {
				return err
			}
			if r.ID != rule.ID && rule.ID != 0 {
				if err := db.Model(&models.FinException{}).Where("series=? AND origin>=?", rule.ID, row.Origin).Update("series", r.ID).Error; err != nil {
					return err
				}
				if err := db.Exec("INSERT INTO fin_files (series,name,data,plan) SELECT ?,name,data,0 FROM fin_files WHERE series=?", r.ID, rule.ID).Error; err != nil {
					return err
				}
			}
			return c.attach(db, 0, r.ID)
		}
	}
	if c.Action == "delete" && rule.ID != 0 && (c.Scope == "all" || c.Scope == "future") {
		if !a.CalendarRepeat || !a.CalendarDelete {
			return invalidFin
		}
		stop := rule.Plan.Date
		if c.Scope == "future" {
			stop = row.Origin
		}
		if stop == "" {
			return invalidFin
		}
		if rule.Stop == "" || stop < rule.Stop {
			rule.Stop = stop
		}
		// Remove only unpaid overrides. Keep closed and paid history.
		var ids []uint
		if err := db.Model(&models.FinException{}).Where("series = ? AND origin >= ? AND plan > 0", rule.ID, stop).
			Where("plan IN (SELECT id FROM fin_plans WHERE closed = 0 AND id NOT IN (SELECT plan FROM fin_payments))").
			Pluck("plan", &ids).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			if err := db.Where("plan IN ?", ids).Delete(&models.FinFile{}).Error; err != nil {
				return err
			}
			if err := db.Where("plan IN ?", ids).Delete(&models.FinException{}).Error; err != nil {
				return err
			}
			if err := db.Delete(&models.FinPlan{}, ids).Error; err != nil {
				return err
			}
		}
		return db.Save(&rule).Error
	}
	if !creating && row.Name == "" {
		return invalidFin
	}
	if row.Series != 0 && (c.Action == "save" || c.Action == "delete") && !a.CalendarRepeat {
		return invalidFin
	}
	if row.ID == 0 && row.Series != 0 {
		if err := db.Create(&row.FinPlan).Error; err != nil {
			return err
		}
		if err := db.Create(&models.FinException{Series: row.Series, Origin: row.Origin, Plan: row.ID}).Error; err != nil {
			return err
		}
	}
	var paid int64
	for _, v := range f.Payments {
		if v.Plan == row.ID {
			paid += v.Amount
		}
	}
	switch c.Action {
	case "move":
		if !a.CalendarEdit || row.ID == 0 || row.Closed || paid >= row.Amount || !finDate(p.Date) ||
			!f.account(row.Account, p.Date) || (row.Series != 0 && !a.CalendarRepeat) {
			return invalidFin
		}
		return db.Model(&row.FinPlan).Update("date", p.Date).Error
	case "delete":
		if !a.CalendarDelete || row.ID == 0 || paid != 0 {
			return invalidFin
		}
		if err := db.Where("plan=?", row.ID).Delete(&models.FinFile{}).Error; err != nil {
			return err
		}
		if err := db.Model(&models.FinException{}).Where("plan=?", row.ID).Update("plan", 0).Error; err != nil {
			return err
		}
		return db.Delete(&row.FinPlan).Error
	case "close":
		if !a.CalendarPay || row.ID == 0 || paid >= row.Amount {
			return invalidFin
		}
		return db.Model(&row.FinPlan).Update("closed", true).Error
	case "save":
		if row.Closed || paid != 0 || row.Series != 0 && p.Agreement != row.Agreement {
			return invalidFin
		}
		p.ID = row.ID
		if err := db.Save(&p).Error; err != nil {
			return err
		}
		if err := c.attach(db, p.ID, 0); err != nil {
			return err
		}
		if !c.Done {
			return nil
		}
		row.FinPlan = p
		c.Payment = models.FinPayment{Amount: p.Amount, Date: p.Date, Account: p.Account}
	case "pay", "unpay":
	default:
		return invalidFin
	}
	v := c.Payment
	v.Plan = row.ID
	if !a.CalendarPay || row.ID == 0 {
		return invalidFin
	}
	if v.ID != 0 {
		var old models.FinPayment
		if db.First(&old, v.ID).Error != nil || old.Plan != v.Plan {
			return invalidFin
		}
		if c.Action == "unpay" {
			return db.Delete(&old).Error
		}
		paid -= old.Amount
	}
	if c.Action == "unpay" || (row.Closed && v.ID == 0) || v.Amount <= 0 || v.Amount > row.Amount-paid || !finDate(v.Date) || v.Date > f.Today || !f.account(v.Account, v.Date) {
		return invalidFin
	}
	return db.Save(&v).Error
}
func (c finCommand) attach(db *gorm.DB, plan, series uint) error {
	for _, file := range c.Files {
		if len(file.Data) == 0 || file.Name == "" {
			return invalidFin
		}
		if err := db.Create(&models.FinFile{Plan: plan, Series: series, Name: file.Name, Data: file.Data}).Error; err != nil {
			return err
		}
	}
	return nil
}
func PaymentCalendar(w http.ResponseWriter, r *http.Request) {
	rights, _ := access.EmployeeRights(r.Context())
	scope, ok := access.From(r.Context())
	if !ok || !rights.CalendarView {
		http.Error(w, "Нет доступа", 403)
		return
	}
	now := time.Now().In(time.FixedZone("Иркутск", 8*3600))
	f := finance{Today: now.Format(financeDate), rights: rights}
	through := r.URL.Query().Get("through")
	if !finDate(through) {
		http.Error(w, "Некорректный период", 400)
		return
	}
	var c finCommand
	if r.Method == "POST" {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&c) != nil {
			http.Error(w, "Проверьте поля и размер файлов", 400)
			return
		}
		if c.Action == "preview" {
			middleware.SkipActivityLog(w)
			if !rights.CalendarRepeat || !validRule(c.Rule) {
				http.Error(w, "Некорректное расписание", 400)
				return
			}
			var dates []string
			occurrences(c.Rule, "2200-12-31", func(_, d string, _ int) bool {
				if d >= f.Today {
					dates = append(dates, d)
				}
				return len(dates) < 5
			})
			json.NewEncoder(w).Encode(dates)
			return
		}
	}
	db := database.ForRequest(r)
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := f.load(tx, scope, through); err != nil {
			return err
		}
		if r.Method == "POST" {
			return f.write(tx, c)
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, invalidFin) {
			http.Error(w, err.Error(), 400)
		} else {
			http.Error(w, "Не удалось обработать платёж. Обновите календарь.", 409)
		}
		return
	}
	if r.Method == "POST" {
		w.WriteHeader(204)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if key := r.URL.Query().Get("file"); key != "" {
		for _, v := range f.Files {
			if strconv.FormatUint(uint64(v.ID), 10) == key && db.First(&v, v.ID).Error == nil {
				w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": v.Name}))
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Write(v.Data)
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(f)
}
