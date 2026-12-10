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
	"project/internal/service"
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
	prepareAccessRouterTest(t) // новый код chat: миграция доступа в изолированной тестовой БД
	if err := db.Exec("INSERT INTO access_policies(user_id,deny_new,manage_users) VALUES(11,1,1)").Error; err != nil {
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
		Items   []service.ActivityEntry `json:"items"`
		HasMore bool                    `json:"has_more"`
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
	if len(first.Items) != 2 || !first.HasMore || first.Items[0].Action != "delete" || !first.Items[0].HasDetails ||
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
	oldName, newName := "Материалы", "Склад"
	createURL, updateURL, deleteURL := changeURL(next.Items[0].ID), changeURL(first.Items[1].ID), changeURL(first.Items[0].ID)
	if first.Items[1].Preview == nil || first.Items[1].HasDetails {
		t.Fatal("единичное изменение должно быть видно прямо в списке")
	}
	createItem, updateItem := next.Items[0].Object, first.Items[1].Object
	if !strings.Contains(createItem, oldName) || !strings.Contains(updateItem, newName) || strings.Contains(updateItem, "№ 1") {
		t.Fatalf("unexpected public captions: %q, %q", createItem, updateItem)
	}
	checkSingle(getChanges(createURL), "create", createItem, models.ActivityFieldChange{Label: "Наименование", After: &oldName}, false)
	checkSingle(getChanges(updateURL), "update", updateItem, models.ActivityFieldChange{Label: "Наименование", Before: &oldName, After: &newName}, false)
	deleted := getChanges(deleteURL + "?limit=1")
	if len(deleted.Items) == 0 || !strings.Contains(deleted.Items[0].Object, "Ремонт") {
		t.Fatalf("expected related expense: %+v", deleted)
	}
	checkSingle(deleted, "update", deleted.Items[0].Object, models.ActivityFieldChange{Label: "Категория", Before: &newName}, true)
	after := strconv.FormatUint(uint64(deleted.Items[0].ID), 10)
	checkSingle(getChanges(deleteURL+"?limit=1&after="+after), "delete", updateItem, models.ActivityFieldChange{Label: "Наименование", Before: &newName}, false)
	request("GET", createURL, "", "", 401)
	request("GET", createURL+"?limit=0", "", "reader", 400)
	request("GET", createURL+"?after=bad", "", "reader", 400)

	legacy := models.ActivityLog{UserLogin: "author", UserID: 11, Action: "create", Object: "Карточка сотрудника"}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if result := getChanges(changeURL(legacy.ID)); result.Items == nil || len(result.Items) != 0 || result.HasMore {
		t.Fatalf("unexpected legacy details: %+v", result)
	}

	request("POST", "/api/users/create", `{"login":"sample","password":"test-only-secret"}`, "author", 200)
	request("POST", "/api/users/update/1", `{"login":"sample","password":"updated-test-secret"}`, "author", 200)
	events := getPage("/api/activity-log?limit=2")
	if len(events.Items) != 2 || events.Items[0].Action != "create" || events.Items[1].ID != legacy.ID || events.Items[1].HasDetails {
		t.Fatalf("unexpected user events: %+v", events)
	}
	var passwordEvent models.ActivityLog
	if err := db.Last(&passwordEvent).Error; err != nil {
		t.Fatal(err)
	}
	if changes := getChanges(changeURL(passwordEvent.ID)); len(changes.Items) != 0 || changes.HasMore {
		t.Fatal("журнал раскрыл служебное изменение")
	}
	// новый код chat: даже в старом массовом событии публичная правка попадает на первую страницу.
	event := models.ActivityLog{UserLogin: "author", UserID: 11, Action: "update", Object: "Карточка сотрудника № 738"}
	if err := db.Create(&event).Error; err != nil {
		t.Fatal(err)
	}
	caption := "Карточка сотрудника № 738 · Иванов Иван"
	rows := make([]models.ActivityChange, 0, 76)
	rawID := "4857071"
	for i := 0; i < 75; i++ {
		rows = append(rows, models.ActivityChange{ActivityLogID: event.ID, Object: caption, Action: "update",
			Fields: []models.ActivityFieldChange{{Label: "Договор №", Before: &rawID}}})
	}
	beforeRate, afterRate := "3000", "3500"
	rows = append(rows, models.ActivityChange{ActivityLogID: event.ID, Object: caption, Action: "update",
		Fields: []models.ActivityFieldChange{{Label: "Договор №", Before: &rawID}, {Label: "Ставка за смену, ₽", Before: &beforeRate, After: &afterRate}}})
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	list := getPage("/api/activity-log?limit=1")
	if len(list.Items) != 1 || list.Items[0].ID != event.ID || list.Items[0].Preview == nil || list.Items[0].HasDetails ||
		!strings.Contains(list.Items[0].Object, "Иванов") || len(list.Items[0].Preview.Fields) != 1 {
		t.Fatalf("unexpected salary preview: %+v", list)
	}
	details := getChanges(changeURL(event.ID) + "?limit=1")
	if len(details.Items) != 1 || details.HasMore || !reflect.DeepEqual(list.Items[0].Preview, &details.Items[0]) {
		t.Fatalf("unexpected salary details: %+v", details)
	}
	for _, path := range []string{"/api/activity-log?limit=1", changeURL(event.ID)} {
		body := request("GET", path, "", "reader", 200).Body.String()
		if strings.Contains(body, rawID) || strings.Contains(body, "№ 738") {
			t.Fatalf("служебный идентификатор попал в %s", path)
		}
	}
	// --------- конец нового кода chat
}

// --------- конец нового кода chat
