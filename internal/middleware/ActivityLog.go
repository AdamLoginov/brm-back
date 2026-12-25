// --------- новый код chat: запись результата действий после проверки JWT
package middleware

import (
	"log"
	"net/http"
	"project/internal/access" // новый код chat
	"project/internal/database"
	"project/internal/models"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

type activityResponse struct {
	http.ResponseWriter
	status  int
	skipped bool
}

// SkipActivityLog исключает операцию, для которой API вернул отчёт без применения изменений.
func SkipActivityLog(w http.ResponseWriter) {
	if result, ok := w.(*activityResponse); ok {
		result.skipped = true
	}
}

func (w *activityResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *activityResponse) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *activityResponse) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func serveWithActivityLog(w http.ResponseWriter, r *http.Request, next http.HandlerFunc, userID uint, login string) {
	action, object := describeActivity(r)
	if action == "" || userID == 0 {
		next(w, r)
		return
	}
	result := &activityResponse{ResponseWriter: w}
	if strings.Contains(r.Pattern, "/agreements/{id}/files/") {
		var agreement models.Agreement
		if database.DB.Select("name", "short_name").First(&agreement, accessID(r.PathValue("id"))).Error == nil {
			title := strings.TrimSpace(agreement.ShortName)
			if title == "" {
				title = agreement.Name
			}
			object = activityRoutes[r.Pattern].object + " · " + title
		}
	}
	if login == "" {
		login = "Пользователь № " + strconv.FormatUint(uint64(userID), 10)
	}
	// --------- новый код chat: фиксируем значения на соединении конкретного запроса.
	started := false
	record := models.ActivityLog{UserID: userID, UserLogin: login, Action: action, Object: object, AccessScope: access.Journal(r.Context())} // новый код chat
	err := database.WithActivityJournal(database.DB, record, func(scoped *gorm.DB) bool {
		started = true
		next(result, database.WithRequestDB(r, scoped))
		return !result.skipped && (result.status == 0 || (result.status >= 200 && result.status < 300))
	})
	if err != nil {
		log.Printf("не удалось записать действие %s пользователя %d: %v", action, userID, err)
		if !started {
			http.Error(w, "Не удалось подготовить журнал действий", http.StatusServiceUnavailable)
		}
	}
	// --------- конец нового кода chat
}

// --------- конец нового кода chat
