// новый код chat: BRM-2, сообщаем только доступность переключателя, без данных чужого офиса.
package handlers

import (
	"errors"
	"github.com/mattn/go-sqlite3"
	"net/http"
	"project/internal/access"
	"project/internal/database"
	"project/internal/models"
	"strconv"
	"strings"
)

func AgreementOfficeAvailability(w http.ResponseWriter, r *http.Request) {
	var current uint64
	if raw := r.URL.Query().Get("agreement_id"); raw != "" {
		var err error
		current, err = strconv.ParseUint(raw, 10, 32)
		if err != nil || current == 0 {
			http.Error(w, "Некорректный договор", 400)
			return
		}
		permissions, ok := access.From(r.Context())
		if !ok || !permissions.Allows(uint(current), "") {
			http.Error(w, "Доступ к договору запрещён", 403)
			return
		}
		if database.DB.First(&models.Agreement{}, current).Error != nil {
			http.Error(w, "Договор не найден", 404)
			return
		}
	}
	var count int64
	if err := database.DB.Model(&models.Agreement{}).Where("is_office = ? AND id <> ?", true, current).Count(&count).Error; err != nil {
		http.Error(w, "Не удалось проверить доступность офиса", 503)
		return
	}
	workJSON(w, map[string]bool{"can_select": count == 0})
}

func officeConflict(w http.ResponseWriter, err error) bool {
	var sqliteError sqlite3.Error
	if errors.As(err, &sqliteError) && sqliteError.ExtendedCode == sqlite3.ErrConstraintUnique && strings.Contains(err.Error(), "agreements.is_office") {
		http.Error(w, "Офис уже назначен другому договору. Обновите форму и повторите сохранение.", http.StatusConflict)
		return true
	}
	return false
}
