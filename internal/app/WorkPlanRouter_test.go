package app

import (
	"encoding/json"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"path/filepath"
	"project/internal/config"
	"project/internal/database"
	"project/internal/handlers"
	"project/internal/models"
	"strings"
	"testing"
)

// Сохранение плана проверяется через те же маршруты и права, что использует диаграмма.
func TestWorkPlanRoutes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "plan.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	prev, key := database.DB, config.JWTKey
	database.DB, config.JWTKey = db, []byte("plan-test")
	t.Cleanup(func() { database.DB, config.JWTKey = prev, key; conn, _ := db.DB(); conn.Close() })
	prepareAccessRouterTest(t)
	if err := db.AutoMigrate(&models.WorkPlan{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Create(&models.Agreement{Name: "Тест"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	token, err := handlers.GenerateToken(1, "tester")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter()
	request := func(method, id, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/agreements/"+id+"/work-plan", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	body := `{"rows":[{"id":"s","stage":true,"name":"Этап"},{"id":"a","parent":"s","name":"Работа без дат"},{"id":"b","parent":"s","name":"Работа со связью","after":["a"]}]}`
	request("PUT", "1", body, 200)
	request("PUT", "1", body, 409)
	request("PUT", "1", `{"version":1,"rows":[{"id":"a","name":"A","after":["b"]},{"id":"b","name":"B","after":["a"]}]}`, 400)
	request("PUT", "1", `{"version":1,"rows":[{"id":"a","stage":true,"parent":"b","name":"A"},{"id":"b","stage":true,"parent":"a","name":"B"}]}`, 400)
	request("PUT", "2", `{"rows":[{"id":"a","stage":true,"name":"A"},{"id":"b","stage":true,"name":"B","parent":"a"},{"id":"m","parent":"b","name":"M","milestone":true,"start":"2026-12-11","end":"2026-12-11","color":"#55aa66","status":"В работе"}]}`, 200)
	for id, n := range map[string]int{"1": 3, "2": 3} {
		var plan models.WorkPlan
		if err := json.Unmarshal([]byte(request("GET", id, "", 200)), &plan); err != nil || len(plan.Rows) != n {
			t.Fatalf("agreement %s: %v, %v", id, plan, err)
		}
	}
	if err := db.Model(&models.Agreement{}).Where("id=1").Update("disabled_groups", 2).Error; err != nil {
		t.Fatal(err)
	}
	request("GET", "1", "", 403)
	request("PUT", "1", body, 403)
	if err := db.Exec("DELETE FROM access_grants WHERE agreement_id=2 AND section='work-plan'").Error; err != nil {
		t.Fatal(err)
	}
	request("GET", "2", "", 403)
	request("PUT", "2", body, 403)
}
