// --------- новый код chat: запись и чтение общего журнала через маршруты сайта
package app

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"project/internal/config"
	"project/internal/database"
	"project/internal/handlers"
	"project/internal/models"
)

func TestActivityLogRoutes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "activity.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB, oldKey := database.DB, config.JWTKey
	database.DB, config.JWTKey = db, []byte("activity-test")
	t.Cleanup(func() { database.DB, config.JWTKey = oldDB, oldKey; conn, _ := db.DB(); conn.Close() })
	if err := db.AutoMigrate(&models.ActivityLog{}, &models.ExpenseCategory{}, &models.Expenses{}); err != nil {
		t.Fatal(err)
	}
	router := NewRouter()
	request := func(method, path, body, login string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if login != "" {
			ids := map[string]uint{"author": 11, "reader": 22}
			token, err := handlers.GenerateToken(ids[login], login)
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	request("GET", "/api/activity-log", "", "", 401)
	category := "/api/expense-categories"
	request("POST", category, `{"name":"Материалы"}`, "author", 200)
	request("PATCH", category+"/1", `{"name":""}`, "author", 400)
	request("PATCH", category+"/1", `{"name":"Склад"}`, "reader", 200)
	request("DELETE", category+"/1", "", "author", 204)
	type page struct {
		Items   []models.ActivityLog `json:"items"`
		HasMore bool                 `json:"has_more"`
	}
	getPage := func(path string) page {
		t.Helper()
		response := request("GET", path, "", "reader", 200)
		var result page
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := getPage("/api/activity-log?limit=2")
	if len(first.Items) != 2 || !first.HasMore || first.Items[0].Action != "delete" || first.Items[0].UserID != 11 ||
		first.Items[0].UserLogin != "author" || first.Items[0].CreatedAt.IsZero() || first.Items[0].Object == "" ||
		first.Items[1].Action != "update" || first.Items[1].UserLogin != "reader" {
		t.Fatalf("unexpected first page: %+v", first)
	}
	next := getPage("/api/activity-log?limit=2&before=" + strconv.FormatUint(uint64(first.Items[1].ID), 10))
	if len(next.Items) != 1 || next.HasMore || next.Items[0].Action != "create" || next.Items[0].UserLogin != "author" {
		t.Fatalf("unexpected second page: %+v", next)
	}
	request("GET", "/api/activity-log?before=bad", "", "reader", 400)
}

// --------- конец нового кода chat
