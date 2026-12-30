package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"project/internal/service"
)

func boardJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	json.NewEncoder(w).Encode(v)
}

func BoardLayout(w http.ResponseWriter, r *http.Request) {
	uid := notificationUser(w, r)
	if uid == 0 {
		return
	}
	db := database.DB.WithContext(r.Context())
	row := models.DashboardLayout{UserID: uid, Name: "main"}
	if r.Method == "PUT" {
		var cfg struct {
			Version int
			Widgets []json.RawMessage
			Filters json.RawMessage
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&cfg) != nil || cfg.Version != 1 || cfg.Widgets == nil || len(cfg.Widgets) > 60 {
			http.Error(w, "Проверьте настройки", 400)
			return
		}
		for _, raw := range cfg.Widgets {
			var obj map[string]any
			if json.Unmarshal(raw, &obj) != nil || obj == nil {
				http.Error(w, "Некорректный виджет", 400)
				return
			}
		}
		b, _ := json.Marshal(cfg)
		row.Config = string(b)
		if db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "name"}}, DoUpdates: clause.AssignmentColumns([]string{"config"})}).Create(&row).Error != nil {
			http.Error(w, "Ошибка сохранения", 500)
			return
		}
		w.WriteHeader(204)
		return
	}
	err := db.Where("user_id=? AND name=?", uid, row.Name).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		boardJSON(w, nil)
		return
	}
	if err != nil {
		http.Error(w, "Ошибка настроек", 500)
		return
	}
	boardJSON(w, json.RawMessage(row.Config))
}

type boardMetric struct{ Key, Title, Source, Unit, Groups, Section string }
type boardQuery struct {
	Metric, From, To, Group, Op string
	IDs                         []uint
}
type boardFact struct {
	Base                                  int64
	A, Person                             uint
	D, Category, Label, Shop, Shift, Link string
	V                                     int64
}
type boardPoint struct {
	Label, Link string
	Value       float64
	Count       int
}
type boardResult struct {
	Value  *float64
	Points []boardPoint
	Error  string
}
type board struct {
	db         *gorm.DB
	uid        uint
	rights     access.EmployeePermissions
	scope      access.Snapshot
	names      map[uint]string
	agreements []service.DashboardAgreement
	metrics    map[string]boardMetric
	today      string
	cache      map[string][]boardFact
	fin        *finance
	through    string
	statements map[uint][]models.WorkStatementDocument
	payroll    map[string][]service.DashboardRow
	office     map[uint]bool
}

func openBoard(w http.ResponseWriter, r *http.Request) *board {
	uid := notificationUser(w, r)
	if uid == 0 {
		return nil
	}
	s, ok := access.From(r.Context())
	if !ok {
		http.Error(w, "Нет доступа", 403)
		return nil
	}
	rights, _ := access.EmployeeRights(r.Context())
	b := &board{db: database.DB.WithContext(r.Context()), uid: uid, scope: s, rights: rights, names: map[uint]string{}, metrics: map[string]boardMetric{}, cache: map[string][]boardFact{}, today: time.Now().In(time.FixedZone("MSK", 10800)).Format(time.DateOnly)}
	if access.Scope(b.db, "", "id").Model(&models.Agreement{}).Select("id,coalesce(nullif(short_name,''),name) as name").Order("name,id").Find(&b.agreements).Error != nil {
		http.Error(w, "Ошибка договоров", 500)
		return nil
	}
	for _, a := range b.agreements {
		b.names[a.ID] = a.Name
	}
	var officeIDs []uint
	if access.Scope(b.db, "", "id").Model(&models.Agreement{}).Where("is_office = ?", true).Pluck("id", &officeIDs).Error != nil {
		http.Error(w, "Ошибка договоров", 500)
		return nil
	}
	b.office = map[uint]bool{}
	for _, id := range officeIDs {
		b.office[id] = true
	}
	seen := map[string]int{}
	for _, name := range b.names {
		seen[name]++
	}
	for i, a := range b.agreements {
		if seen[a.Name] > 1 {
			b.names[a.ID] = fmt.Sprintf("%s · № %d", a.Name, a.ID)
			b.agreements[i].Name = b.names[a.ID]
		}
	}
	b.catalog()
	return b
}
func (b *board) allowed(a uint, section string) bool {
	if _, ok := b.names[a]; !ok {
		return false
	}
	for _, key := range strings.Split(section, "+") {
		if !b.scope.Allows(a, key) {
			return false
		}
	}
	return true
}
func (b *board) catalog() {
	add := func(src, section, unit, groups, spec string) {
		if section != "tasks" && section != "calendar" {
			found := false
			for id := range b.names {
				if b.allowed(id, section) {
					found = true
					break
				}
			}
			if !found {
				return
			}
			groups = "agreement " + groups
		}
		groups = strings.ReplaceAll(groups, "time", "day week month")
		if !b.rights.ViewEmployees {
			groups = strings.ReplaceAll(groups, "employee", "")
		}
		for _, pair := range strings.Split(spec, "|") {
			key, title, _ := strings.Cut(pair, ":")
			b.metrics[key] = boardMetric{key, title, src, unit, strings.TrimSpace(groups), section}
		}
	}
	add("Договоры", "", "", "category", "active:Активные договоры|closed:Завершённые договоры|ends:Сроки окончания")
	add("Договоры", "", "₽", "category", "price:Стоимость договоров")
	add("Договоры", "documents", "₽", "category", "remaining:Остаток стоимости договоров")
	add("Договоры", "documents", "%", "category", "percentDone:Освоение стоимости по актам")
	add("Производство", "work-orders", "", "time shop shift", "positions:Задействованные позиции")
	add("Табель", "timesheet", "чел.", "employee", "unmarked:Без отметки на дату")
	add("Финансы", "expenses", "₽", "time category account", "expense:Сумма расходов|company:Расходы компании|personal:Личные расходы|refund:К возмещению")
	if b.rights.ViewEmployeeSalary {
		add("Финансы", "accruals", "₽", "month", "pay:Начислено к выплате|approved:Согласованные выплаты")
		add("Табель", "accruals", "чел.", "month", "noRate:Без ставки в расчёте")
		for _, m := range []struct{ s, g, k string }{{"advances", "time", "advance:Авансы"}, {"bonuses", "month", "bonus:Премии"}, {"penalties", "time", "penalty:Штрафы"}, {"debts", "time", "debt:Открытые долги"}, {"daily-allowance", "time", "daily:Начислено суточных"}} {
			add("Финансы", m.s, "₽", m.g, m.k)
		}
	}
	add("Табель", "timesheet", "ч", "time employee", "hours:Отработанные часы")
	add("Табель", "timesheet", "", "time employee", "people:На работе|days:Человеко-дни|absent:Прогулы|sick:Больничные|weekend:Выходные|road:Дорога")
	if b.rights.ViewEmployees {
		add("Сотрудники", "", "чел.", "category employee", "staff:Сотрудники|working:Действующие сотрудники|official:Официально трудоустроены|engineers:ИТР|hired:Приняты за период|left:Уволены за период")
		add("Документы", "", "", "category employee", "expired:Просроченные документы|expiring:Истекают за 30 дней")
	}
	add("Производство", "work-orders", "ч", "time shop shift", "book:Часы по книге нарядов|allocated:Распределено|unallocated:Не распределено|excess:Превышение часов")
	add("Производство", "work-orders", "", "time shop shift", "works:Выполненные работы")
	add("Производство", "documents", "ч", "month", "actHours:Часы по актам")
	add("Финансы", "documents", "₽", "month", "labor:Стоимость работ|materials:Материалы подрядчика|acts:Выполнение по актам")
	add("Документы", "documents", "", "month", "noTransfer:Акты без передачи")
	add("Документы", "documents+work-positions+work-orders", "", "month", "staleActs:Неактуальные акты|stale:Ведомости к обновлению|noAct:Ведомости без акта")
	add("Производство", "documents+work-positions+work-orders", "ч", "month shop", "statement:Часы по ведомостям|outside:Вне актов")
	add("Закупки", "orders", "", "time category", "orders:Все заказы|missing:Без счёта|waiting:Ожидают оплаты|paid:Оплачены|received:Получены|partial:Получены частично|late:Задержки поставок|due:Поставки сегодня")
	add("Закупки", "orders", "₽", "time category", "cost:Стоимость заказов")
	add("МТР", "tools", "", "category", "tools:Инструменты|use:В работе|storage:На хранении|broken:Сломано|checks:Просроченные проверки|soon:Проверки за 30 дней")
	add("МТР", "ppe", "шт", "category", "ppe:СИЗ")
	add("МТР", "consumables", "шт", "category", "stock:Расходники|zero:Материалы без остатка")
	add("Задачи", "tasks", "", "category", "mine:Назначены мне|created:Созданы мной|overdue:Просроченные задачи|today:Задачи на сегодня|tomorrow:Задачи на завтра")
	add("Задачи", "tasks", "", "time category", "done:Завершённые задачи")
	if b.rights.CalendarView {
		add("Платёжный календарь", "calendar", "₽", "time agreement", "income:Плановые поступления|out:Плановые расходы|incoming:Фактические поступления|unpaid:Просроченные платежи")
		if b.rights.CalendarBalance {
			add("Платёжный календарь", "calendar", "₽", "day", "balance:Фактический остаток|forecast:Прогноз остатка|gap:Кассовый разрыв")
		}
	}
}
func BoardCatalog(w http.ResponseWriter, r *http.Request) {
	b := openBoard(w, r)
	if b == nil {
		return
	}
	boardJSON(w, map[string]any{"metrics": b.metrics, "agreements": b.agreements, "today": b.today})
}
func BoardData(w http.ResponseWriter, r *http.Request) {
	b := openBoard(w, r)
	if b == nil {
		return
	}
	var qs []boardQuery
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&qs) != nil || len(qs) > 360 {
		http.Error(w, "Проверьте фильтры", 400)
		return
	}
	b.through = b.today
	for _, q := range qs {
		if q.To > b.through && q.To < "2100-01-01" {
			if _, e := time.Parse(time.DateOnly, q.To); e == nil {
				b.through = q.To
			}
		}
	}
	out := make([]boardResult, len(qs))
	for i, q := range qs {
		if r.Context().Err() != nil {
			return
		}
		out[i] = b.query(q)
	}
	boardJSON(w, out)
}
func (b *board) query(q boardQuery) (out boardResult) {
	defer func() {
		if recover() != nil {
			out = boardResult{Error: "Ошибка расчёта"}
		}
	}()
	m, ok := b.metrics[q.Metric]
	if !ok {
		return boardResult{Error: "Нет доступа"}
	}
	start, e := time.Parse(time.DateOnly, q.From)
	end, e2 := time.Parse(time.DateOnly, q.To)
	if e != nil || e2 != nil || start.After(end) || end.Sub(start) > 3660*24*time.Hour || start.Year() < 1900 || end.Year() > 2099 {
		return boardResult{Error: "Проверьте период"}
	}
	if q.Group != "list" && (!strings.Contains(" "+m.Groups+" ", " "+q.Group+" ") || strings.Contains(q.Group, " ") || q.Group == "") {
		return boardResult{Error: "Недоступная группировка"}
	}
	ids := []uint{}
	for _, a := range b.agreements {
		if m.Section != "calendar" && m.Section != "tasks" && !b.allowed(a.ID, m.Section) {
			continue
		}
		if len(q.IDs) == 0 || containsBoardID(q.IDs, a.ID) {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 && m.Section != "tasks" && (m.Section != "calendar" || len(q.IDs) > 0) {
		return boardResult{Error: "Нет доступных договоров"}
	}
	facts, err := b.facts(m, q, ids)
	if err != nil {
		return boardResult{Error: "Данные недоступны"}
	}
	if len(facts) == 0 {
		return
	}
	type bucket struct {
		rows []boardFact
		link string
	}
	groups := map[string]*bucket{}
	for _, f := range facts {
		label := f.Label
		switch q.Group {
		case "agreement":
			label = b.names[f.A]
			if b.office[f.A] {
				label = "Офис · " + label
			}
			if label == "" {
				label = "Общие"
			}
		case "day":
			label = f.D
		case "month":
			if len(f.D) >= 7 {
				label = f.D[:7]
			}
		case "week":
			t, _ := time.Parse(time.DateOnly, f.D)
			label = t.AddDate(0, 0, -(int(t.Weekday())+6)%7).Format(time.DateOnly)
		case "employee":
			label = fmt.Sprintf("Сотрудник № %d", f.Person)
		case "shop":
			label = f.Shop
		case "shift":
			label = f.Shift
		case "category":
			label = f.Category
		case "account":
			label = f.Shop
		case "list":
			label = fmt.Sprintf("%s\x00%d", label, len(groups))
		}
		if label == "" {
			label = "Без категории"
		}
		if groups[label] == nil {
			groups[label] = &bucket{link: f.Link}
		}
		groups[label].rows = append(groups[label].rows, f)
	}
	calc := func(rows []boardFact) float64 {
		if q.Metric == "percentDone" {
			var total, price float64
			for _, r := range rows {
				total += float64(r.V)
				price += float64(r.Base)
			}
			return 100 * total / price
		}
		var n int64
		people := map[uint]bool{}
		for i, f := range rows {
			if f.Person != 0 {
				people[f.Person] = true
			}
			switch q.Op {
			case "min":
				if i == 0 || f.V < n {
					n = f.V
				}
			case "max":
				if i == 0 || f.V > n {
					n = f.V
				}
			default:
				n += f.V
			}
		}
		if q.Op == "unique" || q.Metric == "people" || q.Metric == "positions" || q.Metric == "unmarked" {
			return float64(len(people))
		}
		if q.Op == "count" {
			return float64(len(rows))
		}
		if q.Metric == "balance" || q.Metric == "forecast" {
			return float64(rows[len(rows)-1].V) / 100
		}
		if q.Op == "avg" {
			return float64(n) / 100 / float64(len(rows))
		}
		return float64(n) / 100
	}
	value := calc(facts)
	out.Value = &value
	for k, g := range groups {
		label, _, _ := strings.Cut(k, "\x00")
		out.Points = append(out.Points, boardPoint{label, g.link, calc(g.rows), len(g.rows)})
	}
	sort.Slice(out.Points, func(i, j int) bool { return out.Points[i].Label < out.Points[j].Label })
	return
}
func containsBoardID(ids []uint, id uint) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func (b *board) facts(m boardMetric, q boardQuery, ids []uint) ([]boardFact, error) {
	k := m.Key
	key := fmt.Sprint(k, q.From, q.To, ids, len(q.IDs) == 0)
	if k == "days" {
		key += q.Group
	}
	if rows, ok := b.cache[key]; ok {
		return rows, nil
	}
	var rows []boardFact
	save := func(f boardFact) { rows = append(rows, f) }
	db := b.db
	in := func(d string) bool { return d >= q.From && d <= q.To }
	date := func(d string) string {
		if len(d) >= 10 {
			return d[:10]
		}
		return d
	}
	plus := func(d string, n int) string {
		v, _ := time.Parse(time.DateOnly, d)
		return v.AddDate(0, 0, n).Format(time.DateOnly)
	}
	link := func(a uint, section string) string { return fmt.Sprintf("/agreements/%d%s", a, section) }
	scoped := func() *gorm.DB { return db.Where("agreement_id IN ?", ids) }
	switch k {
	case "remaining", "percentDone":
		var list []models.Agreement
		if err := db.Where("id in ? AND is_office=false", ids).Find(&list).Error; err != nil {
			return nil, err
		}
		var acts []models.CompletedWorkAct
		if err := scoped().Where("period <= ?", q.To[:7]).Find(&acts).Error; err != nil {
			return nil, err
		}
		done := map[uint]int64{}
		for _, act := range acts {
			done[act.AgreementID] += act.Snapshot.Total
		}
		for _, a := range list {
			price := int64(math.Round(a.Price * 100))
			if price <= 0 {
				continue
			}
			n := done[a.ID]
			if k == "remaining" {
				n = price - n
			}
			save(boardFact{A: a.ID, Base: price, V: n, Category: a.Status, Label: b.names[a.ID], Link: link(a.ID, "/documents")})
		}
	case "active", "closed", "price", "ends":
		var list []models.Agreement
		if err := db.Where("id IN ?", ids).Find(&list).Error; err != nil {
			return nil, err
		}
		for _, a := range list {
			f := boardFact{A: a.ID, Label: b.names[a.ID], Link: link(a.ID, ""), Category: a.Status, V: 100}
			switch k {
			case "active":
				if a.Status != "Активный" {
					continue
				}
			case "closed":
				if a.Status != "Закончен" && a.Status != "Законченный" && a.Status != "Завершен" {
					continue
				}
			case "price":
				f.V = int64(math.Round(a.Price * 100))
			case "ends":
				if !in(date(a.DateEnd)) {
					continue
				}
				f.Label += " · " + date(a.DateEnd)
			}
			save(f)
		}
	case "expense", "refund", "personal", "company":
		var list []models.Expenses
		if err := scoped().Preload("Category").Where("substr(coalesce(nullif(expense_date,''),created_at),1,10) between ? and ?", q.From, q.To).Find(&list).Error; err != nil {
			return nil, err
		}
		for _, v := range list {
			if k == "refund" && (v.Account != "employee" || v.IsReimbursed) || k == "personal" && v.Account != "employee" || k == "company" && v.Account != "company" {
				continue
			}
			cents, err := service.ExpenseKopecks(v.Price)
			if err != nil {
				return nil, err
			}
			f := boardFact{A: v.AgreementId, D: date(v.ExpenseDate), V: cents, Label: v.Name, Shop: v.Account, Link: link(v.AgreementId, "/expenses")}
			if f.D == "" {
				f.D = v.CreatedAt.Format(time.DateOnly)
			}
			if v.Category != nil {
				f.Category = v.Category.Name
			}
			if f.Shop == "employee" {
				f.Shop = "Сотрудник"
			} else if f.Shop == "company" {
				f.Shop = "Компания"
			}
			save(f)
		}
	case "pay", "approved", "noRate":
		if q.From[8:] != "01" || plus(q.To, 1)[8:] != "01" {
			return nil, errors.New("month")
		}
		if b.payroll == nil {
			b.payroll = map[string][]service.DashboardRow{}
		}
		pk := fmt.Sprint(ids, q.From, q.To)
		list, ok := b.payroll[pk]
		if !ok {
			var err error
			list, err = service.BoardPayroll(db, ids, q.From[:7], q.To[:7], b.today)
			if err != nil {
				return nil, err
			}
			b.payroll[pk] = list
		}
		for _, v := range list {
			val := v.Payable
			if k == "approved" {
				val = v.ApprovedAmount
			}
			if k == "noRate" {
				val = int64(v.MissingRate) * 100
			}
			save(boardFact{A: v.ID, D: v.Name, V: val, Label: b.names[v.ID], Link: link(v.ID, "")})
		}
	case "advance", "bonus", "debt", "daily", "penalty":
		model := map[string]any{"advance": &models.SalaryAdvance{}, "bonus": &models.SalaryBonus{}, "debt": &models.SalaryDebt{}, "daily": &models.DailyAllowanceAccrual{}, "penalty": &models.SalaryPenalty{}}[k]
		d := "date"
		if k == "bonus" {
			d = "printf('%04d-%02d-01',year,month)"
		}
		query := db.Model(model).Where("agreement_id IN ? and "+d+" between ? and ?", ids, q.From, q.To)
		if k == "debt" {
			query = query.Where("is_closed=false")
		}
		if k == "penalty" {
			query = query.Where("status='active'")
		}
		if err := query.Select("agreement_id as a," + d + " as d,amount_kopecks as v").Scan(&rows).Error; err != nil {
			return nil, err
		}
		for i, v := range rows {
			rows[i].Label = b.names[v.A] + " · " + v.D
		}
	case "unmarked":
		d := min(b.today, q.To)
		if d < q.From {
			break
		}
		t, _ := time.Parse(time.DateOnly, d)
		var months []models.TimeSheetMonth
		if err := scoped().Where("year=? and month=?", t.Year(), t.Month()).Preload("Employees", func(t *gorm.DB) *gorm.DB { return t.Select("id") }).Preload("TimeSheets", "date=?", d).Find(&months).Error; err != nil {
			return nil, err
		}
		for _, month := range months {
			skip := map[uint]bool{}
			for _, id := range month.HiddenEmployeeIDs {
				skip[id] = true
			}
			for _, mark := range month.TimeSheets {
				if strings.TrimSpace(mark.Status) != "" {
					skip[mark.EmployeeCardID] = true
				}
			}
			for _, e := range month.Employees {
				if !skip[e.ID] {
					save(boardFact{A: month.AgreementID, Person: e.ID, D: d, V: 100, Label: b.names[month.AgreementID]})
				}
			}
		}
	case "hours", "people", "days", "absent", "sick", "road", "weekend":
		var list []models.TimeSheet
		if err := scoped().Where("date BETWEEN ? AND ?", q.From, q.To).Find(&list).Error; err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, v := range list {
			n := int64(100)
			if code := map[string]string{"absent": "П", "sick": "Б", "road": "Д", "weekend": "В"}[k]; code != "" {
				if v.Status != code {
					continue
				}
			} else {
				h := service.BoardHours(v.Status)
				if h <= 0 {
					continue
				}
				if k == "hours" {
					n = h
				}
			}
			if k == "days" && q.Group != "agreement" {
				id := fmt.Sprint(v.EmployeeCardID, "/", v.Date)
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			save(boardFact{A: v.AgreementID, D: v.Date, V: n, Person: v.EmployeeCardID, Label: v.Date + " · " + b.names[v.AgreementID]})
		}
	case "staff", "working", "official", "engineers", "hired", "left", "expired", "expiring":
		var list []models.EmployeeCard
		query := scoped().Select("id,agreement_id,surname,name,profession,status,is_itr,officially_employed,start_date,dismissal_date")
		if k == "expired" || k == "expiring" {
			query = query.Preload("EmployeeDocuments", func(t *gorm.DB) *gorm.DB {
				return t.Select("id,employee_card_id,expires_on,document_name").Where("expires_on<>''")
			})
		}
		if err := query.Find(&list).Error; err != nil {
			return nil, err
		}
		for _, v := range list {
			f := boardFact{A: v.AgreementID, Person: v.ID, V: 100, Label: v.Name, Link: fmt.Sprintf("/employeecards/%d", v.ID)}
			if v.Surname != nil {
				f.Label = *v.Surname + " " + f.Label
			}
			if v.Profession != nil {
				f.Category = *v.Profession
			}
			switch k {
			case "expired", "expiring":
				for _, doc := range v.EmployeeDocuments {
					if k == "expired" && doc.ExpiresOn < b.today || k == "expiring" && doc.ExpiresOn >= b.today && doc.ExpiresOn <= plus(b.today, 30) {
						p := f
						p.Label += " · " + doc.DocumentName + " · " + doc.ExpiresOn
						p.Category = doc.DocumentName
						save(p)
					}
				}
				continue
			case "hired":
				if !in(date(v.StartDate)) {
					continue
				}
			case "left":
				if !in(date(v.DismissalDate)) {
					continue
				}
			case "working", "official", "engineers":
				if v.Status || k == "official" && !v.OfficiallyEmployed || k == "engineers" && !v.IsITR {
					continue
				}
			}
			save(f)
		}
	case "positions":
		if err := db.Raw(`select distinct s.agreement_id a,t.position_id person,d.date d,'Цех № '||s.workshop_id shop,'Смена '||s.number shift,100 v from work_order_shifts s join work_order_days d on d.id=s.day_id join work_order_tasks t on t.shift_id=s.id where s.agreement_id in ? and d.date between ? and ? and not t.accounted and t.position_id>0`, ids, q.From, q.To).Scan(&rows).Error; err != nil {
			return nil, err
		}
	case "book", "allocated", "unallocated", "excess", "works":
		type shift struct {
			A                          uint
			D, Shop                    string
			N, Employees, Tasks, Works int64
		}
		var shifts []shift
		err := db.Raw(`select s.agreement_id a,d.date d,s.workshop_id shop,s.number n,
 (select sum(e.hours_hundredths) from work_order_employees e where e.shift_id=s.id) employees,
 (select sum(t.hours_hundredths) from work_order_tasks t where t.shift_id=s.id and not t.accounted) tasks,
 (select count(*) from work_order_tasks t where t.shift_id=s.id and not t.accounted) works
 from work_order_shifts s join work_order_days d on d.id=s.day_id where s.agreement_id in ? and d.date between ? and ?`, ids, q.From, q.To).Scan(&shifts).Error
		if err != nil {
			return nil, err
		}
		for _, v := range shifts {
			n := map[string]int64{"book": v.Employees, "allocated": v.Tasks, "unallocated": max(0, v.Employees-v.Tasks), "excess": max(0, v.Tasks-v.Employees), "works": v.Works * 100}[k]
			save(boardFact{A: v.A, D: v.D, Shop: "Цех № " + v.Shop, Shift: fmt.Sprint("Смена ", v.N), V: n, Label: b.names[v.A] + " · " + v.D, Link: link(v.A, "/work-orders")})
		}
	case "acts", "labor", "materials", "actHours", "noTransfer", "staleActs":
		var list []models.CompletedWorkAct
		query := scoped().Where("period between ? and ?", q.From[:7], q.To[:7])
		if k == "noTransfer" {
			query = query.Where("id not in (select completed_work_act_id from transfer_act_links)")
		}
		if err := query.Find(&list).Error; err != nil {
			return nil, err
		}
		changes := map[uint]map[uint][]string{}
		for _, v := range list {
			if k == "staleActs" {
				if changes[v.AgreementID] == nil {
					c, err := service.CompletedActChanges(db.Where("section.value IS NOT NULL"), v.AgreementID, 0)
					if err != nil {
						return nil, err
					}
					changes[v.AgreementID] = c
				}
				if len(changes[v.AgreementID][v.ID]) == 0 {
					continue
				}
			}
			s := v.Snapshot
			n := map[string]int64{"labor": s.Labor, "materials": s.ContractorMaterials, "acts": s.Total, "actHours": s.Hours, "noTransfer": 100, "staleActs": 100}[k]
			save(boardFact{A: v.AgreementID, D: v.Period + "-01", V: n, Label: "Акт № " + v.Number, Link: link(v.AgreementID, fmt.Sprintf("/documents/acts/%d", v.ID))})
		}
	case "statement", "stale", "noAct", "outside":
		if b.statements == nil {
			b.statements = map[uint][]models.WorkStatementDocument{}
		}
		for _, a := range ids {
			docs, ok := b.statements[a]
			if !ok {
				var err error
				docs, _, err = service.ListStatementSources(db, a, false)
				if err != nil {
					return nil, err
				}
				if err = service.AttachStatementActs(db, a, docs); err != nil {
					return nil, err
				}
				b.statements[a] = docs
			}
			for _, v := range docs {
				if k == "outside" && len(v.Acts) > 0 {
					continue
				}
				if v.Period < q.From[:7] || v.Period > q.To[:7] || k == "stale" && v.Status != "changed" || k == "noAct" && len(v.Acts) > 0 {
					continue
				}
				n := int64(100)
				if k == "statement" || k == "outside" {
					if v.Stats == nil {
						return nil, errors.New("stats")
					}
					n = int64(math.Round(v.Stats.Hours * 100))
				}
				save(boardFact{A: a, D: v.Period + "-01", V: n, Shop: v.WorkshopName, Label: v.Title, Link: link(a, fmt.Sprintf("/documents/statements/%d", v.ID))})
			}
		}
	case "orders", "missing", "waiting", "paid", "received", "partial", "late", "due", "cost":
		var list []models.Order
		query := scoped().Preload("Materials")
		if k != "late" && k != "due" {
			query = query.Where("substr(created_at,1,10) between ? and ?", q.From, q.To)
		}
		if err := query.Find(&list).Error; err != nil {
			return nil, err
		}
		for _, o := range list {
			all, any, late, due := len(o.Materials) > 0, false, false, false
			var amount int64
			for _, item := range o.Materials {
				all = all && item.Received
				any = any || item.Received || item.ReceivedQty > 0
				d := item.DeliveryDate
				if d == "" {
					d = o.DeliveryDate
				}
				if !item.Received && d != "" {
					late = late || d < b.today
					due = due || d == b.today
				}
				if k == "cost" && !o.Cancelled {
					unit, err := service.ExpenseKopecks(item.PriceOrder)
					line := math.Round(float64(unit) * item.Quanity)
					if err != nil || unit <= 0 || item.Quanity <= 0 || line > float64(1<<53-1-amount) {
						return nil, errors.New("price")
					}
					amount += int64(line)
				}
			}
			if k != "orders" && o.Cancelled || k == "missing" && (!o.Status || o.IsPaid) || k == "waiting" && (o.Status || o.IsPaid) || k == "paid" && !o.IsPaid || k == "received" && !all || k == "partial" && (!any || all) || k == "late" && (!o.IsPaid || !late) || k == "due" && (!o.IsPaid || !due) {
				continue
			}
			if k != "cost" {
				amount = 100
			}
			save(boardFact{A: o.AgreementID, D: o.CreatedAt.Format(time.DateOnly), Category: o.SupplierName, V: amount, Label: fmt.Sprint("Заказ № ", o.ID, " · ", o.SupplierName), Link: link(o.AgreementID, fmt.Sprintf("/orders?order=%d", o.ID))})
		}
	case "tools", "use", "storage", "broken", "checks", "soon":
		var list []models.Tool
		if err := scoped().Find(&list).Error; err != nil {
			return nil, err
		}
		for _, v := range list {
			d := v.NextInspectionDate
			if k == "use" && v.UsageStatus == "storage" || k == "storage" && v.UsageStatus != "storage" || k == "broken" && v.Status != "broken" || k == "checks" && (d == "" || d >= b.today) || k == "soon" && (d < b.today || d > plus(b.today, 30)) {
				continue
			}
			save(boardFact{A: v.AgreementID, V: 100, Category: v.Name, Label: v.Name + " " + d, Link: "/mtr"})
		}
	case "ppe", "stock", "zero":
		var model any = &models.Ppe{}
		if k == "stock" {
			model = &models.Consumable{}
		}
		if k == "zero" {
			model = &models.MtrMaterial{}
		}
		query := scoped().Model(model)
		v := "quantity*100"
		if k == "zero" {
			query = query.Where("quantity=0")
			v = "100"
		}
		if err := query.Select("agreement_id as a,name as label,name as category," + v + " as v").Scan(&rows).Error; err != nil {
			return nil, err
		}
	case "mine", "created", "today", "tomorrow", "overdue", "done":
		var tasks []models.Task
		query := db.Model(&models.Task{})
		assigned := "(exists(select 1 from task_assignees ta where ta.task_id=tasks.id and ta.user_id=?) or (to_user_id=? and not exists(select 1 from task_assignees ta where ta.task_id=tasks.id)))"
		if k == "created" {
			query = query.Where("from_user_id=?", b.uid)
		} else {
			query = query.Where(assigned, b.uid, b.uid)
		}
		if err := query.Where("status=?", k == "done").Find(&tasks).Error; err != nil {
			return nil, err
		}
		for _, v := range tasks {
			d := v.DueDate
			if k == "done" {
				if v.CompletedAt == nil {
					continue
				}
				d = v.CompletedAt.Format(time.DateOnly)
				if !in(d) {
					continue
				}
			}
			if k == "today" && d != b.today || k == "tomorrow" && d != plus(b.today, 1) || k == "overdue" && (d == "" || d >= b.today) {
				continue
			}
			save(boardFact{D: d, V: 100, Category: fmt.Sprint("Приоритет ", v.Priority), Label: v.Message, Link: "/tasks"})
		}
	default:
		if m.Section != "calendar" {
			return nil, errors.New("unknown")
		}
		if b.fin == nil {
			f := &finance{Today: b.today, rights: b.rights}
			if err := f.load(db, b.scope, b.through); err != nil {
				return nil, err
			}
			b.fin = f
		}
		f := b.fin
		balance := k == "balance" || k == "forecast" || k == "gap"
		if balance && (!f.Balance || len(f.Accounts) == 0 || len(q.IDs) > 0) {
			return nil, errors.New("balance")
		}
		paid := map[uint]int64{}
		moves := map[string]int64{}
		for _, a := range f.Accounts {
			moves[a.Date] += a.Opening
		}
		for _, a := range f.Adjustments {
			if a.Target == 0 {
				moves[a.Date] += a.Amount
			}
		}
		for _, p := range f.Payments {
			plan := f.plans[p.Plan]
			paid[p.Plan] += p.Amount
			if plan.Income {
				moves[p.Date] += p.Amount
			} else {
				moves[p.Date] -= p.Amount
			}
			if k == "incoming" && plan.Income && in(p.Date) && (len(q.IDs) == 0 || containsBoardID(ids, plan.Agreement)) {
				save(boardFact{A: plan.Agreement, D: p.Date, V: p.Amount, Label: plan.Name, Link: "/payment-calendar"})
			}
		}
		for _, p := range f.Plans {
			if p.Closed || len(q.IDs) > 0 && !containsBoardID(ids, p.Agreement) {
				continue
			}
			n := p.Amount - paid[p.ID]
			if n <= 0 {
				continue
			}
			if balance && k != "balance" {
				d := max(p.Date, b.today)
				if p.Income {
					moves[d] += n
				} else {
					moves[d] -= n
				}
			}
			due := max(p.Date, b.today)
			if k == "unpaid" && !p.Income && p.Date < b.today || in(due) && (k == "income" && p.Income || k == "out" && !p.Income) {
				if k == "unpaid" { due = p.Date }
				save(boardFact{A: p.Agreement, D: due, V: n, Label: p.Name, Link: "/payment-calendar"})
			}
		}
		if balance {
			first := q.From
			last := q.To
			if k == "balance" {
				last = min(last, b.today)
			} else if k == "gap" {
				first = max(first, b.today)
			}
			var value int64
			for d, n := range moves {
				if d < first {
					value += n
				}
			}
			for d := first; d <= last; d = plus(d, 1) {
				value += moves[d]
				if k == "gap" && value >= 0 {
					continue
				}
				save(boardFact{D: d, V: value, Label: d, Link: "/payment-calendar"})
				if k == "gap" {
					break
				}
			}
		}
	}
	b.cache[key] = rows
	return rows, nil
}
