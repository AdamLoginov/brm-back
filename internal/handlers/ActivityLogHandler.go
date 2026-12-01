// --------- новый код chat: постраничная выдача журнала от новых действий к старым
package handlers

import (
	"net/http"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/service"
	"strconv"
)

func ActivityLogHandler(w http.ResponseWriter, r *http.Request) {
	if middleware.CurrentUserID(r) == 0 {
		http.Error(w, "Требуется вход", http.StatusUnauthorized)
		return
	}
	limit := 50
	var before uint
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
		before = uint(id)
	}
	// новый код chat: пропускаем скрытые действия до расчёта границы страницы.
	items, hasMore, err := service.ReadActivityEntries(database.DB.WithContext(r.Context()), before, limit)
	if err != nil {
		http.Error(w, "Не удалось загрузить журнал действий", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	workJSON(w, map[string]interface{}{"items": items, "has_more": hasMore})
}

// новый код chat: подробности запрашиваются отдельно, включая крупные операции импорта
func ActivityChangesHandler(w http.ResponseWriter, r *http.Request) {
	if middleware.CurrentUserID(r) == 0 {
		http.Error(w, "Требуется вход", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 63)
	if err != nil || id == 0 {
		http.Error(w, "Некорректный номер записи журнала", http.StatusBadRequest)
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			http.Error(w, "Размер страницы должен быть от 1 до 100", http.StatusBadRequest)
			return
		}
	}
	var after uint
	if raw := r.URL.Query().Get("after"); raw != "" {
		cursor, err := strconv.ParseUint(raw, 10, 63)
		if err != nil {
			http.Error(w, "Некорректная граница страницы", http.StatusBadRequest)
			return
		}
		after = uint(cursor)
	}
	items, hasMore, err := service.ReadActivityChanges(database.DB.WithContext(r.Context()), uint(id), after, limit) // новый код chat
	if err != nil {
		http.Error(w, "Не удалось загрузить изменения", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	workJSON(w, map[string]interface{}{"items": items, "has_more": hasMore})
}

// --------- конец нового кода chat
