// --------- новый код chat: панель доступна любому авторизованному пользователю.
package handlers

import (
	"encoding/json"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"project/internal/service"
	"strconv"
)

// Новый код chat: общий список получателей системной задачи о сроке документа.
func SystemNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	db := database.ForRequest(r)
	rights, _ := access.EmployeeRights(r.Context())
	if r.Method == http.MethodPut {
		if !rights.CanManageAccess() {
			http.Error(w, "Нет права изменять настройки", 403)
			return
		}
		var input models.SystemNotificationRule
		if !workDecode(w, r, &input) {
			return
		}
		input.Kind = service.SystemNotificationsKey
		if input.AllUsers {
			input.UserIDs = nil
		} else if len(input.UserIDs) > 0 {
			var count int64
			if err := db.Model(&models.User{}).Where("id IN ?", input.UserIDs).Count(&count).Error; err != nil {
				http.Error(w, "Ошибка проверки пользователей", 500)
				return
			}
			if int(count) != len(input.UserIDs) {
				http.Error(w, "Обновите список пользователей", 400)
				return
			}
		}
		if err := db.Save(&input).Error; err != nil {
			http.Error(w, "Не удалось сохранить получателей", 500)
			return
		}
		w.WriteHeader(204)
		return
	}
	rule, err := service.SystemNotificationRecipients(db)
	if err != nil {
		http.Error(w, "Не удалось загрузить получателей", 500)
		return
	}
	workJSON(w, map[string]any{"rule": rule, "can_edit": rights.CanManageAccess()})
}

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
