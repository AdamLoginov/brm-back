// --------- новый код chat: постраничная выдача журнала от новых действий к старым
package handlers

import (
	"net/http"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"strconv"
)

func ActivityLogHandler(w http.ResponseWriter, r *http.Request) {
	if middleware.CurrentUserID(r) == 0 {
		http.Error(w, "Требуется вход", http.StatusUnauthorized)
		return
	}
	limit := 50
	query := database.DB.Model(&models.ActivityLog{})
	if value := r.URL.Query().Get("limit"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 100 {
			http.Error(w, "Размер страницы должен быть от 1 до 100", http.StatusBadRequest)
			return
		}
		limit = n
	}
	if value := r.URL.Query().Get("before"); value != "" {
		id, err := strconv.ParseUint(value, 10, 63)
		if err != nil || id == 0 {
			http.Error(w, "Некорректная граница страницы", http.StatusBadRequest)
			return
		}
		query = query.Where("id < ?", id)
	}
	items := []models.ActivityLog{}
	if err := query.Order("id DESC").Limit(limit + 1).Find(&items).Error; err != nil {
		http.Error(w, "Не удалось загрузить журнал действий", http.StatusInternalServerError)
		return
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	w.Header().Set("Cache-Control", "no-store")
	workJSON(w, map[string]interface{}{"items": items, "has_more": hasMore})
}

// --------- конец нового кода chat
