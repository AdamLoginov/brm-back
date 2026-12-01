// --------- новый код chat: запись и чтение общего журнала через маршруты сайта
package app

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"reflect"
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
	if err := db.AutoMigrate(&models.ActivityLog{}, &models.ActivityChange{}, &models.ExpenseCategory{}, &models.Expenses{}, &models.User{}); err != nil {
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
	// новый код chat: при удалении одной категории очистится ссылка у связанного расхода.
	categoryID := uint(1)
	if err := db.Create(&models.Expenses{Name: "Ремонт", CategoryID: &categoryID}).Error; err != nil {
		t.Fatal(err)
	}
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

	// --------- новый код chat: проверяем историю значений через те же маршруты, что использует страница.
	type changesPage struct {
		Items   []models.ActivityChange `json:"items"`
		HasMore bool                    `json:"has_more"`
	}
	changeURL := func(entryID uint) string {
		return "/api/activity-log/" + strconv.FormatUint(uint64(entryID), 10) + "/changes"
	}
	getChanges := func(path string) changesPage {
		t.Helper()
		w := request("GET", path, "", "reader", 200)
		var result changesPage
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	checkSingle := func(result changesPage, action, object string, field models.ActivityFieldChange, hasMore bool) {
		t.Helper()
		if len(result.Items) != 1 || result.HasMore != hasMore {
			t.Fatalf("unexpected details page: %+v", result)
		}
		item := result.Items[0]
		if item.ID == 0 || item.Action != action || item.Object != object || !reflect.DeepEqual(item.Fields, []models.ActivityFieldChange{field}) {
			t.Fatalf("unexpected %s details: %+v; expected field %+v", action, item, field)
		}
	}
	oldName, newName, categoryNumber := "Материалы", "Склад", "1"
	createURL, updateURL, deleteURL := changeURL(next.Items[0].ID), changeURL(first.Items[1].ID), changeURL(first.Items[0].ID)
	checkSingle(getChanges(createURL), "create", "Категория расходов № 1 · Материалы", models.ActivityFieldChange{Label: "Наименование", After: &oldName}, false)
	checkSingle(getChanges(updateURL), "update", "Категория расходов № 1 · Склад", models.ActivityFieldChange{Label: "Наименование", Before: &oldName, After: &newName}, false)
	deleted := getChanges(deleteURL + "?limit=1")
	checkSingle(deleted, "update", "Расход № 1 · Ремонт", models.ActivityFieldChange{Label: "Категория №", Before: &categoryNumber}, true)
	after := strconv.FormatUint(uint64(deleted.Items[0].ID), 10)
	checkSingle(getChanges(deleteURL+"?limit=1&after="+after), "delete", "Категория расходов № 1 · Склад", models.ActivityFieldChange{Label: "Наименование", Before: &newName}, false)
	request("GET", createURL, "", "", 401)
	request("GET", createURL+"?limit=0", "", "reader", 400)
	request("GET", createURL+"?after=bad", "", "reader", 400)

	legacy := models.ActivityLog{UserLogin: "author", UserID: 11, Action: "create", Object: "Старая запись"}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if result := getChanges(changeURL(legacy.ID)); result.Items == nil || len(result.Items) != 0 || result.HasMore {
		t.Fatalf("unexpected legacy details: %+v", result)
	}

	request("POST", "/api/users/create", `{"login":"sample","password":"test-only-secret"}`, "author", 200)
	request("POST", "/api/users/update/1", `{"login":"sample","password":"updated-test-secret"}`, "author", 200)
	events := getPage("/api/activity-log?limit=2")
	if len(events.Items) != 2 || events.Items[0].Action != "update" || events.Items[1].Action != "create" {
		t.Fatalf("unexpected user events: %+v", events)
	}
	checkSingle(getChanges(changeURL(events.Items[0].ID)), "update", "Пользователь № 1 · sample", models.ActivityFieldChange{Label: "Пароль", Hidden: true}, false)
	// --------- конец нового кода chat
}

// --------- конец нового кода chat
