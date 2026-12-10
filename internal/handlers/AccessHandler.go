// --------- новый код chat: панель доступна любому авторизованному пользователю.
package handlers

import (
	"encoding/json"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"strconv"
)

func CurrentAccessHandler(w http.ResponseWriter, r *http.Request) {
	s, err := access.Effective(database.DB, middleware.CurrentUserID(r)) // новый код chat: BRM-3
	if err != nil {
		http.Error(w, "Не удалось загрузить права", 500)
		return
	}
	if r.URL.Query().Get("include_employees") != "1" {
		workJSON(w, s)
		return
	}
	rights, _ := access.EmployeeRights(r.Context())
	workJSON(w, map[string]any{"grants": s, "employees": rights})
}
func UserAccessHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil || id == 0 {
		http.Error(w, "Некорректный пользователь", 400)
		return
	}
	var user models.User
	if database.DB.Preload("EmployeeCard").First(&user, id).Error != nil {
		http.Error(w, "Пользователь не найден", 404)
		return
	}
	if r.Method == "PUT" {
		rights, _ := access.EmployeeRights(r.Context())
		if !rights.CanManageAccess() {
			http.Error(w, "Нет права изменять настройки доступа", http.StatusForbidden)
			return
		}
		var input access.Settings
		if !workDecode(w, r, &input) {
			return
		}
		if err := access.Save(database.ForRequest(r), uint(id), input); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.WriteHeader(204)
		return
	}
	var policy access.Policy
	if err := database.DB.First(&policy, "user_id=?", id).Error; err != nil {
		http.Error(w, "Не удалось загрузить настройки", 500)
		return
	}
	s, err := access.Load(database.DB, uint(id))
	if err != nil {
		http.Error(w, "Не удалось загрузить права", 500)
		return
	}
	var agreements []struct {
		ID     uint   `json:"agreement_id"`
		Name   string `json:"name"`
		Number string `json:"number"`
	}
	if err := database.DB.Model(&models.Agreement{}).Select("id,name,number").Order("name,id").Scan(&agreements).Error; err != nil {
		http.Error(w, "Не удалось загрузить договоры", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	name := user.EmployeeCard.Name
	if user.EmployeeCard.Surname != nil {
		name = *user.EmployeeCard.Surname + " " + name
	}
	if user.EmployeeCard.MiddleName != nil {
		name += " " + *user.EmployeeCard.MiddleName
	}
	json.NewEncoder(w).Encode(map[string]any{"employee_permissions": policy.EmployeePermissions, "login": user.Login, "full_name": name, "deny_new": policy.DenyNew, "agreements": agreements, "sections": access.Sections, "grants": s})
}

// --------- конец нового кода chat
