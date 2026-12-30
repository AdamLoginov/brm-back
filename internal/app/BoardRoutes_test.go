package app

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"project/internal/config"
	"project/internal/database"
	"project/internal/models"
)

func TestBoardRoutes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "board.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	old, key := database.DB, config.JWTKey
	database.DB = db
	config.JWTKey = []byte("dashboard-test")
	t.Cleanup(func() { database.DB = old; config.JWTKey = key; conn, _ := db.DB(); conn.Close() })
	if err = db.AutoMigrate(&models.DashboardLayout{}, &models.User{}, &models.Agreement{}, &models.Expenses{}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		if err = db.Create(&models.User{Login: fmt.Sprint("reader", i)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	prepareAccessRouterTest(t)
	router := NewRouter()
	call := func(id int, method, endpoint, body string) string {
		t.Helper()
		token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"user_id": id, "exp": time.Now().Add(time.Hour).Unix()}).SignedString(config.JWTKey)
		r := httptest.NewRequest(method, "/api/dashboard/"+endpoint, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code >= 300 {
			t.Fatalf("%s %d %s", endpoint, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call(1, "PUT", "layout", `{"Version":1,"Widgets":[{"title":"mine-1"}]}`)
	call(2, "PUT", "layout", `{"Version":1,"Widgets":[{"title":"mine-2"}]}`)
	for i := 1; i <= 2; i++ {
		if !strings.Contains(call(i, "GET", "layout", ""), fmt.Sprint("mine-", i)) {
			t.Fatal("wrong owner")
		}
		if !strings.Contains(call(i, "GET", "catalog", ""), "metrics") {
			t.Fatal("catalog")
		}
		if !strings.Contains(call(i, "POST", "data", `[{"Metric":"forbidden"}]`), "Нет доступа") {
			t.Fatal("metrics")
		}
	}
}
