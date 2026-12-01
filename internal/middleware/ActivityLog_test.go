// --------- новый код chat: успешные действия, автор и исключение ошибочных запросов
package middleware

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"project/internal/database"
	"project/internal/models"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestActivityLogSuccessfulAction(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "activity.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	old := database.DB
	database.DB = db
	t.Cleanup(func() {
		database.DB = old
		conn, _ := db.DB()
		conn.Close()
	})
	if err := db.AutoMigrate(&models.ActivityLog{}, &models.ActivityChange{}); err != nil { // новый код chat
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	status := http.StatusNoContent
	mux.HandleFunc("DELETE /api/expense-categories/{id}", func(w http.ResponseWriter, r *http.Request) {
		serveWithActivityLog(w, r, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		}, 7, "misha")
	})
	for _, status = range []int{http.StatusBadRequest, http.StatusNoContent} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/expense-categories/15", nil))
		if rec.Code != status {
			t.Fatalf("status %d, want %d", rec.Code, status)
		}
	}
	// новый код chat: Excel может вернуть 200 с результатами проверки и откатить все изменения.
	mux.HandleFunc("POST /api/agreements/{id}/work-orders/books/{bookId}/excel/{excelAction}", func(w http.ResponseWriter, r *http.Request) {
		serveWithActivityLog(w, r, func(w http.ResponseWriter, _ *http.Request) {
			SkipActivityLog(w)
			w.WriteHeader(http.StatusOK)
		}, 7, "misha")
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/agreements/15/work-orders/books/2/excel/confirm", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("rolled-back import status: %d", rec.Code)
	}
	var rows []models.ActivityLog
	if err := db.Find(&rows).Error; err != nil || len(rows) != 1 {
		t.Fatalf("events: %d, err: %v", len(rows), err)
	}
	row := rows[0]
	if row.UserID != 7 || row.UserLogin != "misha" || row.CreatedAt.IsZero() || row.Action != "delete" || row.Object == "" {
		t.Fatalf("unexpected event: %+v", row)
	}
}

// --------- конец нового кода chat
