package handlers

import (
	"encoding/json"
	"gorm.io/gorm"
	"net/http"
	"net/mail"
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"regexp"
	"strings"
)

type directorChoice struct {
	ID             uint
	Name, Position string
}

func directorQuery(db *gorm.DB) *gorm.DB {
	return db.Model(&models.EmployeeCard{}).
		Select("id, trim(coalesce(surname,'') || ' ' || name || ' ' || coalesce(middle_name,'')) AS name, coalesce(profession,'') AS position")
}

func resolveDirector(db *gorm.DB, c *models.Company) (bool, error) {
	var employee directorChoice
	result := directorQuery(db).Where("id = ?", c.DirectorID).Scan(&employee)
	if result.RowsAffected > 0 {
		c.Director, c.Position = employee.Name, employee.Position
	}
	return result.RowsAffected > 0, result.Error
}

func currentCompany(db *gorm.DB) (models.Company, error) {
	var c models.Company
	result := db.Limit(1).Find(&c, 1)
	if result.RowsAffected == 0 {
		c.Name = "ООО «БРМ»"
	}
	if c.Accounts == nil {
		c.Accounts = []models.CompanyAccount{}
		if c.Bank != "" || c.BIK != "" || c.Account != "" || c.Correspondent != "" {
			c.Accounts = append(c.Accounts, models.CompanyAccount{
				Bank: c.Bank, BIK: c.BIK, Account: c.Account, Correspondent: c.Correspondent,
			})
		}
	}
	if result.Error == nil && c.DirectorID != 0 {
		_, err := resolveDirector(db, &c)
		return c, err
	}
	return c, result.Error
}

var companyDigits = regexp.MustCompile("^[0-9]+$")

func validCompany(c *models.Company) bool {
	for _, s := range []*string{&c.Name, &c.FullName, &c.Director, &c.Position, &c.INN, &c.KPP, &c.OGRN, &c.OKPO, &c.LegalAddress, &c.PostalAddress, &c.Phone, &c.Email} {
		*s = strings.TrimSpace(*s)
		if len([]rune(*s)) > 500 {
			return false
		}
	}
	if c.Email != "" {
		a, err := mail.ParseAddress(c.Email)
		if err != nil || a.Address != c.Email {
			return false
		}
	}
	for s, n := range map[*string]int{&c.INN: 10, &c.KPP: 9, &c.OGRN: 13, &c.OKPO: 8} {
		if *s != "" && (len(*s) != n || !companyDigits.MatchString(*s)) {
			return false
		}
	}
	return c.Name != ""
}

func validCompanyAccounts(accounts []models.CompanyAccount) bool {
	seen := make(map[[2]string]bool)
	for i := range accounts {
		a := &accounts[i]
		a.Bank = strings.TrimSpace(a.Bank)
		if len([]rune(a.Bank)) > 500 {
			return false
		}
		for s, n := range map[*string]int{&a.BIK: 9, &a.Account: 20, &a.Correspondent: 20} {
			*s = strings.TrimSpace(*s)
			if *s != "" && (len(*s) != n || !companyDigits.MatchString(*s)) {
				return false
			}
		}
		if *a == (models.CompanyAccount{}) {
			return false
		}
		key := [2]string{a.BIK, a.Account}
		if a.Account != "" && seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func Company(w http.ResponseWriter, r *http.Request) {
	db := database.ForRequest(r)
	w.Header().Set("Cache-Control", "no-store")
	rights, _ := access.EmployeeRights(r.Context())
	if r.Method == http.MethodGet && r.URL.Query().Get("directors") == "1" {
		if !rights.CanManageAccess() || !rights.ViewEmployees {
			http.Error(w, "Нет доступа к списку сотрудников", 403)
			return
		}
		choices := []directorChoice{}
		if err := directorQuery(db).Order("surname, name, middle_name").Scan(&choices).Error; err != nil {
			http.Error(w, "Не удалось загрузить сотрудников", 500)
			return
		}
		workJSON(w, choices)
		return
	}
	if r.Method == http.MethodGet {
		c, err := currentCompany(db)
		if err != nil {
			http.Error(w, "Не удалось загрузить компанию", 500)
			return
		}
		workJSON(w, c)
		return
	}
	if !rights.CanManageAccess() {
		http.Error(w, "Нет права изменять данные компании", 403)
		return
	}
	var c models.Company
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&c) != nil || !validCompany(&c) {
		http.Error(w, "Проверьте наименование, реквизиты и электронную почту", 400)
		return
	}
	stored, err := currentCompany(db)
	if err != nil {
		http.Error(w, "Не удалось загрузить компанию", 500)
		return
	}
	// Preserve legacy text until an employee is selected. Never trust client-supplied names.
	c.Director, c.Position = stored.Director, stored.Position
	if c.DirectorID != stored.DirectorID {
		if !rights.ViewEmployees {
			http.Error(w, "Нет доступа к списку сотрудников", 403)
			return
		}
		if c.DirectorID == 0 {
			c.Director, c.Position = "", ""
		} else if found, err := resolveDirector(db, &c); err != nil || !found {
			http.Error(w, "Выберите сотрудника из списка", 400)
			return
		}
	}
	if c.Accounts == nil {
		c.Accounts = stored.Accounts
	}
	if !validCompanyAccounts(c.Accounts) {
		http.Error(w, "Проверьте банковские реквизиты. Пустые и повторяющиеся счета недопустимы.", 400)
		return
	}
	c.ID = 1
	old := c.Revision
	c.Revision++
	var result *gorm.DB
	if old == 0 {
		result = db.Create(&c)
	} else {
		result = db.Model(&models.Company{}).Where("id = ? AND revision = ?", 1, old).Select("*").Omit("ID").Updates(&c)
	}
	if result.Error != nil || result.RowsAffected != 1 {
		http.Error(w, "Не удалось сохранить карточку. Обновите страницу и проверьте актуальные данные.", 409)
		return
	}
	workJSON(w, c)
}
