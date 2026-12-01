// --------- новый код chat: запись результата действий после проверки JWT
package middleware

import (
	"log"
	"net/http"
	"project/internal/database"
	"project/internal/models"
	"strconv"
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
	next(result, r)
	if result.skipped || (result.status != 0 && (result.status < 200 || result.status >= 300)) {
		return
	}
	if login == "" {
		login = "Пользователь № " + strconv.FormatUint(uint64(userID), 10)
	}
	record := models.ActivityLog{UserID: userID, UserLogin: login, Action: action, Object: object}
	if err := database.DB.Create(&record).Error; err != nil {
		log.Printf("не удалось записать действие %s пользователя %d: %v", action, userID, err)
	}
}

// --------- конец нового кода chat
